package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

func TestOpeningRepo(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewOpeningRepo(pool)
	prices := NewPriceRepo(pool)
	platform, asset := seedPlatform(t, pool, 1), seedAsset(t, pool, "AAA")
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cost := dec(t, "4.123456789")
	o := domain.Opening{PlatformID: platform, AssetID: asset, Quantity: dec(t, "10.5"), AverageCost: &cost, CostCurrency: domain.ARS, AsOf: asOf, Source: "balanz"}
	price := domain.Price{AssetID: asset, Price: dec(t, "9.25"), Currency: domain.ARS, Source: "balanz", QuotedAt: asOf}

	if err := repo.Apply(ctx, 1, []domain.Opening{o}, []domain.Price{price}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.List(ctx, 1)
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	g := got[0]
	if g.UserID != 1 || g.PlatformID != platform || g.AssetID != asset || !g.Quantity.Equal(o.Quantity) ||
		g.AverageCost == nil || !g.AverageCost.Equal(cost) || g.CostCurrency != domain.ARS || !g.AsOf.Equal(asOf) || g.Source != "balanz" {
		t.Errorf("List = %+v, want %+v", g, o)
	}

	// A second apply replaces the same position (one row) and a NULL cost reads back nil.
	replaced := domain.Opening{PlatformID: platform, AssetID: asset, Quantity: dec(t, "12"), CostCurrency: domain.ARS, AsOf: asOf.AddDate(0, 0, 1), Source: "balanz"}
	price.Price = dec(t, "9.5")
	if err := repo.Apply(ctx, 1, []domain.Opening{replaced}, []domain.Price{price}); err != nil {
		t.Fatal(err)
	}
	if got, err = repo.List(ctx, 1); err != nil || len(got) != 1 || !got[0].Quantity.Equal(replaced.Quantity) ||
		got[0].AverageCost != nil || !got[0].AsOf.Equal(replaced.AsOf) {
		t.Errorf("List after replace = %+v, %v, want %+v", got, err, replaced)
	}
	if stored, err := prices.List(ctx, 1, asset); err != nil || len(stored) != 1 || !stored[0].Price.Equal(price.Price) {
		t.Errorf("prices = %+v, %v, want one at %s", stored, err, price.Price)
	}
}

func TestOpeningRepoApplyIsAtomic(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewOpeningRepo(pool)
	platform, asset := seedPlatform(t, pool, 1), seedAsset(t, pool, "AAA")
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	o := domain.Opening{PlatformID: platform, AssetID: asset, Quantity: dec(t, "1"), CostCurrency: domain.ARS, AsOf: at, Source: "balanz"}
	badPrice := domain.Price{AssetID: 999999, Price: dec(t, "1"), Currency: domain.ARS, Source: "balanz", QuotedAt: at}

	if err := repo.Apply(ctx, 1, []domain.Opening{o}, []domain.Price{badPrice}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("Apply with unknown asset err = %v, want ErrConflict", err)
	}
	if got, err := repo.List(ctx, 1); err != nil || len(got) != 0 {
		t.Errorf("List after failed Apply = %+v, %v, want empty", got, err)
	}
}

func TestOpeningRepoUserIsolation(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewOpeningRepo(pool)
	user2 := seedUser(t, pool)
	platform, asset := seedPlatform(t, pool, 1), seedAsset(t, pool, "AAA")
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	o := domain.Opening{PlatformID: platform, AssetID: asset, Quantity: dec(t, "1"), CostCurrency: domain.ARS, AsOf: at, Source: "balanz"}

	// The platform belongs to user 1: user 2 cannot open a position on it.
	if err := repo.Apply(ctx, user2, []domain.Opening{o}, nil); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Apply on another user's platform err = %v, want ErrConflict", err)
	}
	if err := repo.Apply(ctx, 1, []domain.Opening{o}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.List(ctx, user2); err != nil || len(got) != 0 {
		t.Errorf("List as user2 = %+v, %v, want empty", got, err)
	}
}
