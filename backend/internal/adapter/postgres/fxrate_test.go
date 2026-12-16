package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// testPool connects to TEST_DATABASE_URL and wipes the data tables (keeping
// the default user), so the database must be disposable: its name has to end
// in _test. Skips when unset so plain `go test` needs no DB, but fails in CI.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL must be set in CI")
		}
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var name string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(name, "_test") {
		t.Fatalf("refusing to wipe database %q: its name must end in _test", name)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		TRUNCATE fx_rates, prices, opening_positions, transactions, assets, platforms RESTART IDENTITY;
		DELETE FROM users WHERE id <> 1`); err != nil {
		t.Fatal(err)
	}
	return pool
}

func dec(t *testing.T, s string) decimal.Decimal {
	t.Helper()
	d, err := decimal.NewFromString(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMigrateSeedsDefaultUser(t *testing.T) {
	pool := testPool(t)
	var id int64
	if err := pool.QueryRow(context.Background(), "SELECT min(id) FROM users").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if id != 1 {
		t.Errorf("default user id = %d, want 1", id)
	}
}

func TestFXRateRepo(t *testing.T) {
	ctx := context.Background()
	repo := NewFXRateRepo(testPool(t))
	t0 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	if _, err := repo.Latest(ctx, domain.FXMEP); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("empty Latest err = %v, want ErrNotFound", err)
	}

	// Precision a float64 cannot hold must survive the roundtrip.
	old := domain.FXQuote{Kind: domain.FXMEP, FXRate: domain.FXRate{Buy: dec(t, "1100.5"), Sell: dec(t, "1110.25")}, Source: "a", QuotedAt: t0}
	want := domain.FXQuote{Kind: domain.FXMEP, FXRate: domain.FXRate{Buy: dec(t, "1234567890.123456789012"), Sell: dec(t, "0.000000000001")}, Source: "b", QuotedAt: t0.Add(time.Hour)}
	other := domain.FXQuote{Kind: domain.FXCCL, FXRate: domain.FXRate{Buy: dec(t, "1"), Sell: dec(t, "2")}, Source: "a", QuotedAt: t0.Add(2 * time.Hour)}
	for _, q := range []domain.FXQuote{want, old, other} {
		if err := repo.Save(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	got, err := repo.Latest(ctx, domain.FXMEP)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != want.Kind || got.Source != want.Source || !got.QuotedAt.Equal(want.QuotedAt) ||
		!got.Buy.Equal(want.Buy) || !got.Sell.Equal(want.Sell) {
		t.Errorf("Latest = %+v, want %+v", got, want)
	}

	// Same (kind, source, quoted_at) overwrites instead of failing.
	want.Buy = dec(t, "1300")
	if err := repo.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, _ = repo.Latest(ctx, domain.FXMEP); !got.Buy.Equal(want.Buy) {
		t.Errorf("Buy after resave = %s, want %s", got.Buy, want.Buy)
	}
}

func TestFXRateRepoAt(t *testing.T) {
	ctx := context.Background()
	repo := NewFXRateRepo(testPool(t))
	t0 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	maxAge := 6 * time.Hour

	if _, err := repo.At(ctx, domain.FXMEP, t0, maxAge); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("empty At err = %v, want ErrNotFound", err)
	}

	// MEP at t0-2h (older), t0-1h (expected), t0+1h (after at); CCL at t0-30m must not leak in.
	for _, s := range []struct {
		kind domain.FXKind
		src  string
		at   time.Time
	}{
		{domain.FXMEP, "older", t0.Add(-2 * time.Hour)},
		{domain.FXMEP, "want", t0.Add(-time.Hour)},
		{domain.FXMEP, "after", t0.Add(time.Hour)},
		{domain.FXCCL, "other", t0.Add(-30 * time.Minute)},
	} {
		q := domain.FXQuote{Kind: s.kind, FXRate: domain.FXRate{Buy: dec(t, "1"), Sell: dec(t, "2")}, Source: s.src, QuotedAt: s.at}
		if err := repo.Save(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	got, err := repo.At(ctx, domain.FXMEP, t0, maxAge)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "want" || got.Kind != domain.FXMEP || !got.QuotedAt.Equal(t0.Add(-time.Hour)) {
		t.Errorf("At = %+v, want latest MEP quote <= at (source want)", got)
	}

	// Boundaries are inclusive: quoted_at == at and at-quoted_at == maxAge both match.
	if got, err = repo.At(ctx, domain.FXMEP, t0.Add(time.Hour), maxAge); err != nil || got.Source != "after" {
		t.Errorf("At(at == quoted_at) = %+v, %v, want source after", got, err)
	}
	tight := 30 * time.Minute
	if got, err = repo.At(ctx, domain.FXMEP, t0.Add(-time.Hour+tight), tight); err != nil || got.Source != "want" {
		t.Errorf("At(age == maxAge) = %+v, %v, want source want", got, err)
	}

	// Only quotes after at: nothing eligible.
	if _, err := repo.At(ctx, domain.FXMEP, t0.Add(-3*time.Hour), maxAge); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("At before every quote err = %v, want ErrNotFound", err)
	}
	// Newest quote <= at is older than maxAge: stale, no fallback to older rows.
	if _, err := repo.At(ctx, domain.FXMEP, t0.Add(-time.Hour+tight+time.Second), tight); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("At with stale quote err = %v, want ErrNotFound", err)
	}
	// Kind without quotes.
	if _, err := repo.At(ctx, domain.FXOficial, t0, maxAge); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("At other kind err = %v, want ErrNotFound", err)
	}
}

// Three sources quoting the same instant: Latest must pick the last inserted
// (highest id), not an arbitrary row.
func TestFXRateRepoLatestTieBreak(t *testing.T) {
	ctx := context.Background()
	repo := NewFXRateRepo(testPool(t))
	t0 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	for _, src := range []string{"a", "b", "c"} {
		q := domain.FXQuote{Kind: domain.FXMEP, FXRate: domain.FXRate{Buy: dec(t, "1"), Sell: dec(t, "2")}, Source: src, QuotedAt: t0}
		if err := repo.Save(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.Latest(ctx, domain.FXMEP)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "c" {
		t.Errorf("Latest source = %q, want %q (highest id)", got.Source, "c")
	}
}
