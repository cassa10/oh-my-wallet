package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

func TestAssetRepo(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewAssetRepo(pool)

	cedear, err := repo.Create(ctx, domain.Asset{Ticker: "AAPL", Kind: domain.AssetCedear, Currency: domain.ARS, CedearRatio: dec(t, "10.5"), Underlying: "AAPL.US"})
	if err != nil {
		t.Fatal(err)
	}
	if cedear.ID == 0 {
		t.Fatal("Create did not set ID")
	}
	got, err := repo.Get(ctx, cedear.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Ticker != "AAPL" || got.Kind != domain.AssetCedear || got.Currency != domain.ARS ||
		!got.CedearRatio.Equal(dec(t, "10.5")) || got.Underlying != "AAPL.US" {
		t.Errorf("Get = %+v", got)
	}

	// A non-cedear ignores CedearRatio; empty Underlying is NULL. Both read back as zero values.
	stock, err := repo.Create(ctx, domain.Asset{Ticker: "MSFT", Kind: domain.AssetStock, Currency: domain.USD, CedearRatio: dec(t, "3")})
	if err != nil {
		t.Fatal(err)
	}
	if !stock.CedearRatio.IsZero() {
		t.Errorf("Create stock returned CedearRatio %s, want 0 (what is stored)", stock.CedearRatio)
	}
	var ratioNull, underNull bool
	if err := pool.QueryRow(ctx, `SELECT cedear_ratio IS NULL, underlying IS NULL FROM assets WHERE id = $1`, stock.ID).Scan(&ratioNull, &underNull); err != nil {
		t.Fatal(err)
	}
	if !ratioNull || !underNull {
		t.Errorf("stock: cedear_ratio IS NULL = %v, underlying IS NULL = %v, want both true", ratioNull, underNull)
	}
	if got, _ = repo.Get(ctx, stock.ID); !got.CedearRatio.IsZero() || got.Underlying != "" {
		t.Errorf("Get stock = %+v, want zero ratio and empty underlying", got)
	}

	list, err := repo.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != cedear.ID || list[1].ID != stock.ID {
		t.Errorf("List = %+v, %v, want [cedear stock] by id", list, err)
	}

	stock.Ticker, stock.Underlying = "MSFT2", "MSFT"
	if err := repo.Update(ctx, stock); err != nil {
		t.Fatal(err)
	}
	if got, _ = repo.Get(ctx, stock.ID); got.Ticker != "MSFT2" || got.Underlying != "MSFT" {
		t.Errorf("Get after Update = %+v", got)
	}

	if err := repo.Delete(ctx, stock.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, stock.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get after Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, stock.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, stock); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update of deleted err = %v, want ErrNotFound", err)
	}
}

func TestAssetRepoErrors(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewAssetRepo(pool)

	a, err := repo.Create(ctx, domain.Asset{Ticker: "BTC", Kind: domain.AssetCrypto, Currency: domain.USD})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Create(ctx, domain.Asset{Ticker: "BTC", Kind: domain.AssetCrypto, Currency: domain.USD}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("duplicate Create err = %v, want ErrConflict", err)
	}
	// Same ticker with another currency is a different asset.
	b, err := repo.Create(ctx, domain.Asset{Ticker: "BTC", Kind: domain.AssetCrypto, Currency: domain.ARS})
	if err != nil {
		t.Fatal(err)
	}
	b.Currency = domain.USD
	if err := repo.Update(ctx, b); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Update into duplicate err = %v, want ErrConflict", err)
	}

	// Validate normally blocks these; the DB CHECK is the last defense.
	if _, err := repo.Create(ctx, domain.Asset{Ticker: "X", Kind: domain.AssetCedear, Currency: domain.ARS}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("cedear without ratio err = %v, want ErrInvalid", err)
	}
	if _, err := repo.Create(ctx, domain.Asset{Ticker: "X", Kind: "nope", Currency: domain.ARS}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("bad kind err = %v, want ErrInvalid", err)
	}

	if _, err := repo.Get(ctx, 12345); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get missing err = %v, want ErrNotFound", err)
	}

	// An asset referenced by a price cannot be deleted.
	if _, err := pool.Exec(ctx, `INSERT INTO prices (user_id, asset_id, price, currency, source, quoted_at) VALUES (1, $1, 1, 'USD', 'manual', now())`, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, a.ID); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Delete of referenced asset err = %v, want ErrConflict", err)
	}
}
