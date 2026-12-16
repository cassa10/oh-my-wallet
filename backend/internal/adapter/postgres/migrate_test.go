package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/cassa10/oh-my-wallet/backend/migrations"
)

func TestSchemaConstraints(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	var platform, asset, user2 int64
	for q, dst := range map[string]*int64{
		`INSERT INTO platforms (user_id, name, kind, country, base_currency) VALUES (1, 'p', 'bank', 'AR', 'ARS') RETURNING id`: &platform,
		`INSERT INTO assets (ticker, kind, currency) VALUES ('AAA', 'stock', 'USD') RETURNING id`:                               &asset,
		`INSERT INTO users DEFAULT VALUES RETURNING id`:                                                                         &user2,
	} {
		if err := pool.QueryRow(ctx, q).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	sub := strings.NewReplacer("{platform}", fmt.Sprint(platform), "{asset}", fmt.Sprint(asset), "{user2}", fmt.Sprint(user2)).Replace
	const (
		txHead   = `INSERT INTO transactions (user_id, platform_id, asset_id, side, quantity, price, currency, executed_at`
		openHead = `INSERT INTO opening_positions (user_id, platform_id, asset_id, quantity, average_cost, cost_currency, as_of, source`
		fk       = "23503"
		check    = "23514"
	)
	bad := []struct{ name, sql, code string }{
		{"platform of another user", txHead + `) VALUES ({user2}, {platform}, {asset}, 'buy', 1, 10, 'USD', now())`, fk},
		{"zero quantity", txHead + `) VALUES (1, {platform}, {asset}, 'buy', 0, 10, 'USD', now())`, check},
		{"negative price", txHead + `) VALUES (1, {platform}, {asset}, 'buy', 1, -1, 'USD', now())`, check},
		{"tx currency", txHead + `) VALUES (1, {platform}, {asset}, 'buy', 1, 10, 'EUR', now())`, check},
		{"zero fx snapshot", txHead + `, fx_mep_sell) VALUES (1, {platform}, {asset}, 'buy', 1, 10, 'USD', now(), 0)`, check},
		{"platform currency", `INSERT INTO platforms (user_id, name, kind, country, base_currency) VALUES (1, 'x', 'bank', 'AR', 'EUR')`, check},
		{"asset currency", `INSERT INTO assets (ticker, kind, currency) VALUES ('B', 'stock', 'EUR')`, check},
		{"cedear without ratio", `INSERT INTO assets (ticker, kind, currency) VALUES ('C', 'cedear', 'ARS')`, check},
		{"cedear zero ratio", `INSERT INTO assets (ticker, kind, currency, cedear_ratio) VALUES ('C', 'cedear', 'ARS', 0)`, check},
		{"fx buy zero", `INSERT INTO fx_rates (kind, buy, sell, source, quoted_at) VALUES ('mep', 0, 1, 's', now())`, check},
		{"fx empty source", `INSERT INTO fx_rates (kind, buy, sell, source, quoted_at) VALUES ('mep', 1, 1, '', now())`, check},
		{"negative quote", `INSERT INTO prices (user_id, asset_id, price, currency, source, quoted_at) VALUES (1, {asset}, -1, 'USD', 'manual', now())`, check},
		{"price empty source", `INSERT INTO prices (user_id, asset_id, price, currency, source, quoted_at) VALUES (1, {asset}, 1, 'USD', '', now())`, check},
		{"price without user", `INSERT INTO prices (asset_id, price, currency, source, quoted_at) VALUES ({asset}, 1, 'USD', 'manual', now())`, "23502"},
		{"price of unknown user", `INSERT INTO prices (user_id, asset_id, price, currency, source, quoted_at) VALUES (999999, {asset}, 1, 'USD', 'manual', now())`, fk},
		{"opening of another user's platform", openHead + `) VALUES ({user2}, {platform}, {asset}, 1, 4, 'ARS', '2026-12-01', 'balanz')`, fk},
		{"opening zero quantity", openHead + `) VALUES (1, {platform}, {asset}, 0, 4, 'ARS', '2026-12-01', 'balanz')`, check},
		{"opening negative cost", openHead + `) VALUES (1, {platform}, {asset}, 1, -1, 'ARS', '2026-12-01', 'balanz')`, check},
		{"opening cost currency", openHead + `) VALUES (1, {platform}, {asset}, 1, 4, 'EUR', '2026-12-01', 'balanz')`, check},
		{"opening empty source", openHead + `) VALUES (1, {platform}, {asset}, 1, 4, 'ARS', '2026-12-01', '')`, check},
		{"opening without as_of", `INSERT INTO opening_positions (user_id, platform_id, asset_id, quantity, cost_currency, source) VALUES (1, {platform}, {asset}, 1, 'ARS', 'balanz')`, "23502"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, sub(tt.sql))
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tt.code {
				t.Errorf("err = %v, want SQLSTATE %s", err, tt.code)
			}
		})
	}

	good := []string{
		txHead + `, fx_mep_buy, fx_mep_sell, fx_mep_source) VALUES (1, {platform}, {asset}, 'buy', 1.5, 0, 'USD', now(), 1100, 1110, 'src')`,
		`INSERT INTO assets (ticker, kind, currency, cedear_ratio) VALUES ('C', 'cedear', 'ARS', 10)`,
		openHead + `) VALUES (1, {platform}, {asset}, 1, NULL, 'ARS', '2026-12-01', 'balanz')`, // NULL cost is allowed
	}
	for _, q := range good {
		if _, err := pool.Exec(ctx, sub(q)); err != nil {
			t.Errorf("valid insert failed: %v", err)
		}
	}
}

func TestPricesPerUser(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	var asset, user2 int64
	for q, dst := range map[string]*int64{
		`INSERT INTO assets (ticker, kind, currency) VALUES ('AAA', 'stock', 'USD') RETURNING id`: &asset,
		`INSERT INTO users DEFAULT VALUES RETURNING id`:                                           &user2,
	} {
		if err := pool.QueryRow(ctx, q).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	const ins = `INSERT INTO prices (user_id, asset_id, price, currency, source, quoted_at) VALUES ($1, $2, 1, 'USD', $3, '2026-01-01T00:00:00Z')`
	if _, err := pool.Exec(ctx, ins, 1, asset, "manual"); err != nil {
		t.Fatalf("first price: %v", err)
	}
	// The same quote for another user is a different row.
	if _, err := pool.Exec(ctx, ins, user2, asset, "manual"); err != nil {
		t.Errorf("same quote for another user: %v", err)
	}
	_, err := pool.Exec(ctx, ins, 1, asset, "manual")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Errorf("duplicate quote for the same user: err = %v, want SQLSTATE 23505", err)
	}
}

func TestMigrationsDownUp(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	// Reverting only 00004, then 00003 and 00004, catches indexes/constraints the Down
	// forgets, which DownTo(0) hides by dropping the tables.
	for _, version := range []int64{3, 2} {
		if _, err := p.DownTo(ctx, version); err != nil {
			t.Fatalf("down to %d: %v", version, err)
		}
		if _, err := p.Up(ctx); err != nil {
			t.Fatalf("up after down to %d: %v", version, err)
		}
	}
	if _, err := p.DownTo(ctx, 0); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	var id int64
	if err := pool.QueryRow(ctx, "SELECT min(id) FROM users").Scan(&id); err != nil || id != 1 {
		t.Errorf("default user after down+up: id=%d err=%v, want 1", id, err)
	}
}
