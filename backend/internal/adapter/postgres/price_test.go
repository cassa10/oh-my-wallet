package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

func samePrice(a, b domain.Price) bool {
	return a.ID == b.ID && a.UserID == b.UserID && a.AssetID == b.AssetID && a.Price.Equal(b.Price) &&
		a.Currency == b.Currency && a.Source == b.Source && a.QuotedAt.Equal(b.QuotedAt)
}

func TestPriceRepo(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewPriceRepo(pool)
	a1, a2 := seedAsset(t, pool, "AAA"), seedAsset(t, pool, "BBB")
	t0 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	mk := func(asset int64, source string, at time.Time) domain.Price {
		t.Helper()
		p, err := repo.Create(ctx, domain.Price{UserID: 1, AssetID: asset, Price: dec(t, "1234567890.123456789"), Currency: domain.USD, Source: source, QuotedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if p.ID == 0 {
			t.Fatal("Create did not set ID")
		}
		return p
	}
	old := mk(a1, "manual", t0)
	// Same quoted_at as tie: the later insert (higher id) comes first.
	tieA := mk(a1, "src-a", t0.Add(time.Hour))
	tieB := mk(a1, "src-b", t0.Add(time.Hour))
	other := mk(a2, "manual", t0.Add(2*time.Hour))

	got, err := repo.Get(ctx, 1, old.ID)
	if err != nil || !samePrice(got, old) {
		t.Errorf("Get = %+v, %v, want %+v", got, err, old)
	}

	all, err := repo.List(ctx, 1, 0)
	if err != nil || len(all) != 4 || all[0].ID != other.ID || all[1].ID != tieB.ID || all[2].ID != tieA.ID || all[3].ID != old.ID {
		t.Errorf("List all = %+v, %v, want [other tieB tieA old]", all, err)
	}
	byAsset, err := repo.List(ctx, 1, a1)
	if err != nil || len(byAsset) != 3 || byAsset[0].ID != tieB.ID || byAsset[1].ID != tieA.ID || byAsset[2].ID != old.ID {
		t.Errorf("List a1 = %+v, %v, want [tieB tieA old]", byAsset, err)
	}
	if none, err := repo.List(ctx, 1, 12345); err != nil || len(none) != 0 {
		t.Errorf("List unknown asset = %+v, %v, want empty", none, err)
	}

	old.Price, old.Source = dec(t, "7.5"), "edited"
	if err := repo.Update(ctx, old); err != nil {
		t.Fatal(err)
	}
	if got, _ = repo.Get(ctx, 1, old.ID); !samePrice(got, old) {
		t.Errorf("Get after Update = %+v, want %+v", got, old)
	}

	if err := repo.Delete(ctx, 1, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, 1, old.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get after Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, 1, old.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, old); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update of deleted err = %v, want ErrNotFound", err)
	}
}

func TestPriceRepoUserIsolation(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewPriceRepo(pool)
	user2 := seedUser(t, pool)
	asset := seedAsset(t, pool, "AAA")
	at := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	p, err := repo.Create(ctx, domain.Price{UserID: 1, AssetID: asset, Price: dec(t, "10"), Currency: domain.USD, Source: "manual", QuotedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, user2, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get as user2 err = %v, want ErrNotFound", err)
	}
	if list, err := repo.List(ctx, user2, 0); err != nil || len(list) != 0 {
		t.Errorf("List as user2 = %+v, %v, want empty", list, err)
	}
	hijack := p
	hijack.UserID, hijack.Price = user2, dec(t, "99")
	if err := repo.Update(ctx, hijack); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update as user2 err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, user2, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Delete as user2 err = %v, want ErrNotFound", err)
	}
	if got, err := repo.Get(ctx, 1, p.ID); err != nil || !samePrice(got, p) {
		t.Errorf("price changed by user2: %+v, %v, want %+v", got, err, p)
	}

	// The same quote for another user is a different row; a repeat for the same user conflicts.
	if _, err := repo.Create(ctx, domain.Price{UserID: user2, AssetID: asset, Price: dec(t, "10"), Currency: domain.USD, Source: "manual", QuotedAt: at}); err != nil {
		t.Errorf("same quote for user2: %v", err)
	}
	if _, err := repo.Create(ctx, domain.Price{UserID: 1, AssetID: asset, Price: dec(t, "11"), Currency: domain.USD, Source: "manual", QuotedAt: at}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("duplicate quote err = %v, want ErrConflict", err)
	}
}

func TestPriceRepoErrors(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	repo := NewPriceRepo(pool)
	asset := seedAsset(t, pool, "AAA")
	at := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	base := domain.Price{UserID: 1, AssetID: asset, Price: dec(t, "10"), Currency: domain.USD, Source: "manual", QuotedAt: at}

	unknownAsset, unknownUser := base, base
	unknownAsset.AssetID, unknownUser.UserID = 12345, 999999
	for name, p := range map[string]domain.Price{"unknown asset": unknownAsset, "unknown user": unknownUser} {
		if _, err := repo.Create(ctx, p); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("Create with %s err = %v, want ErrNotFound", name, err)
		}
	}

	// Validate normally blocks these; the DB CHECK is the last defense.
	neg, empty := base, base
	neg.Price, empty.Source = dec(t, "-1"), ""
	for name, p := range map[string]domain.Price{"negative price": neg, "empty source": empty} {
		if _, err := repo.Create(ctx, p); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("Create with %s err = %v, want ErrInvalid", name, err)
		}
	}

	// Update into an existing (user, asset, source, quoted_at) conflicts; to an unknown asset is not found.
	a, err := repo.Create(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	b := base
	b.Source = "other"
	if b, err = repo.Create(ctx, b); err != nil {
		t.Fatal(err)
	}
	b.Source = "manual"
	if err := repo.Update(ctx, b); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Update into duplicate err = %v, want ErrConflict", err)
	}
	a.AssetID = 12345
	if err := repo.Update(ctx, a); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update to unknown asset err = %v, want ErrNotFound", err)
	}
	if _, err := repo.Get(ctx, 1, 12345); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get missing err = %v, want ErrNotFound", err)
	}
}
