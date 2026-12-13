package postgres

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

func txBase(t *testing.T, user, platform, asset int64, at time.Time) domain.TxRecord {
	t.Helper()
	return domain.TxRecord{
		UserID: user, PlatformID: platform, AssetID: asset, Kind: domain.TxBuy,
		Quantity: dec(t, "1.123456789"), Price: dec(t, "1234567890.123456789"), Currency: domain.USD, ExecutedAt: at,
	}
}

func sameTx(t *testing.T, got, want domain.TxRecord) {
	t.Helper()
	if got.ID != want.ID || got.UserID != want.UserID || got.PlatformID != want.PlatformID || got.AssetID != want.AssetID ||
		got.Kind != want.Kind || !got.Quantity.Equal(want.Quantity) || !got.Price.Equal(want.Price) ||
		got.Currency != want.Currency || got.Notes != want.Notes || !got.ExecutedAt.Equal(want.ExecutedAt) ||
		len(got.FX) != len(want.FX) {
		t.Errorf("tx = %+v, want %+v", got, want)
		return
	}
	for k, w := range want.FX {
		g, ok := got.FX[k]
		if !ok || !g.Buy.Equal(w.Buy) || !g.Sell.Equal(w.Sell) || g.Source != w.Source {
			t.Errorf("FX[%s] = %+v (present %v), want %+v", k, g, ok, w)
		}
	}
}

func fxPoint(t *testing.T, buy, sell, src string) domain.FXPoint {
	t.Helper()
	return domain.FXPoint{Buy: dec(t, buy), Sell: dec(t, sell), Source: src}
}

// seedTx returns a repo plus a user-1 platform and asset ready to reference.
func seedTx(t *testing.T) (*pgxpool.Pool, *TransactionRepo, int64, int64) {
	t.Helper()
	pool := testPool(t)
	return pool, NewTransactionRepo(pool, testCipher(t)), seedPlatform(t, pool, 1), seedAsset(t, pool, "AAA")
}

func TestTransactionRepoRoundTrip(t *testing.T) {
	ctx := context.Background()
	pool, repo, platform, asset := seedTx(t)
	at := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	const secret = "pagado con tarjeta secreta"

	want := txBase(t, 1, platform, asset, at)
	want.Notes = secret
	want.FX = domain.FXSnapshot{
		domain.FXOficial: fxPoint(t, "1000.5", "1010.25", "bna"),
		domain.FXMEP:     fxPoint(t, "1100", "1110", "dolarapi"),
		domain.FXCCL:     fxPoint(t, "1150.123456789", "1160", "bluelytics"),
		domain.FXCripto:  fxPoint(t, "1200", "1210", "criptoya"),
	}
	created, err := repo.Create(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 {
		t.Fatal("Create did not set ID")
	}
	want.ID = created.ID

	got, err := repo.Get(ctx, 1, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	sameTx(t, got, want)
	sameTx(t, created, got)

	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT notes_enc FROM transactions WHERE id = $1`, created.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 || bytes.Contains(raw, []byte(secret)) {
		t.Errorf("notes_enc = %q: want non-empty ciphertext without the plaintext", raw)
	}
	checkAAD(t, raw, "transactions", "notes_enc", 1, secret)

	// Update replaces every mutable field, including dropping FX kinds and clearing notes.
	want.Kind, want.Quantity, want.Notes = domain.TxSell, dec(t, "2"), ""
	want.PlatformID, want.AssetID = seedPlatform(t, pool, 1), seedAsset(t, pool, "BBB")
	want.Price, want.Currency, want.ExecutedAt = dec(t, "42.5"), domain.ARS, at.Add(48*time.Hour)
	want.FX = domain.FXSnapshot{domain.FXCCL: fxPoint(t, "1", "2", "x")}
	if err := repo.Update(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, err = repo.Get(ctx, 1, want.ID); err != nil {
		t.Fatal(err)
	}
	sameTx(t, got, want)
	var nulls int
	var notesNull bool
	if err := pool.QueryRow(ctx, `
		SELECT notes_enc IS NULL, num_nulls(fx_oficial_buy, fx_oficial_sell, fx_oficial_source,
			fx_mep_buy, fx_mep_sell, fx_mep_source, fx_cripto_buy, fx_cripto_sell, fx_cripto_source)
		FROM transactions WHERE id = $1`, want.ID).Scan(&notesNull, &nulls); err != nil {
		t.Fatal(err)
	}
	if !notesNull || nulls != 9 {
		t.Errorf("after Update: notes_enc IS NULL = %v, null fx columns = %d, want true and 9", notesNull, nulls)
	}

	if err := repo.Delete(ctx, 1, want.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, 1, want.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get after Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, 1, want.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second Delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, want); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update of deleted err = %v, want ErrNotFound", err)
	}
}

// A partial snapshot must not invent the missing kinds, neither on read nor in the DB.
func TestTransactionRepoPartialFX(t *testing.T) {
	ctx := context.Background()
	pool, repo, platform, asset := seedTx(t)
	at := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	mepOnly := txBase(t, 1, platform, asset, at)
	mepOnly.FX = domain.FXSnapshot{domain.FXMEP: fxPoint(t, "1100", "1110", "dolarapi")}
	noFX := txBase(t, 1, platform, asset, at)

	for name, want := range map[string]domain.TxRecord{"mep only": mepOnly, "no fx": noFX} {
		created, err := repo.Create(ctx, want)
		if err != nil {
			t.Fatal(err)
		}
		want.ID = created.ID
		got, err := repo.Get(ctx, 1, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.FX == nil {
			t.Errorf("%s: FX is nil, want a non-nil map", name)
		}
		sameTx(t, got, want)
		var notesNull bool
		var nulls int
		if err := pool.QueryRow(ctx, `
			SELECT notes_enc IS NULL, num_nulls(fx_oficial_buy, fx_oficial_sell, fx_oficial_source,
				fx_mep_buy, fx_mep_sell, fx_mep_source, fx_ccl_buy, fx_ccl_sell, fx_ccl_source,
				fx_cripto_buy, fx_cripto_sell, fx_cripto_source)
			FROM transactions WHERE id = $1`, created.ID).Scan(&notesNull, &nulls); err != nil {
			t.Fatal(err)
		}
		wantNulls := 12 - 3*len(want.FX)
		if !notesNull || nulls != wantNulls {
			t.Errorf("%s: notes_enc IS NULL = %v, null fx columns = %d, want true and %d", name, notesNull, nulls, wantNulls)
		}
	}
}

func TestTransactionRepoUserIsolation(t *testing.T) {
	ctx := context.Background()
	pool, repo, platform, asset := seedTx(t)
	user2 := seedUser(t, pool)
	platform2 := seedPlatform(t, pool, user2)
	at := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	mine := txBase(t, 1, platform, asset, at)
	mine.Notes = "private"
	mine, err := repo.Create(ctx, mine)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := repo.Get(ctx, user2, mine.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get as user2 err = %v, want ErrNotFound", err)
	}
	if list, err := repo.List(ctx, user2, domain.TxFilter{}); err != nil || len(list) != 0 {
		t.Errorf("List as user2 = %+v, %v, want empty", list, err)
	}
	hijack := mine
	hijack.UserID, hijack.PlatformID, hijack.Notes = user2, platform2, "hijacked"
	if err := repo.Update(ctx, hijack); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update as user2 err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, user2, mine.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Delete as user2 err = %v, want ErrNotFound", err)
	}
	got, err := repo.Get(ctx, 1, mine.ID)
	if err != nil {
		t.Fatal(err)
	}
	sameTx(t, got, mine)

	// A transaction cannot point at a platform of another user (composite FK).
	cross := txBase(t, 1, platform2, asset, at)
	if _, err := repo.Create(ctx, cross); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Create with platform of user2 err = %v, want ErrNotFound", err)
	}
	mine.PlatformID = platform2
	if err := repo.Update(ctx, mine); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update to platform of user2 err = %v, want ErrNotFound", err)
	}
}

func TestTransactionRepoErrors(t *testing.T) {
	ctx := context.Background()
	_, repo, platform, asset := seedTx(t)
	at := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	noAsset, noPlatform, noUser, badQty := txBase(t, 1, platform, 12345, at), txBase(t, 1, 12345, asset, at),
		txBase(t, 999999, platform, asset, at), txBase(t, 1, platform, asset, at)
	badQty.Quantity = dec(t, "0")
	for name, tc := range map[string]struct {
		r    domain.TxRecord
		want error
	}{
		"unknown asset":    {noAsset, domain.ErrNotFound},
		"unknown platform": {noPlatform, domain.ErrNotFound},
		"unknown user":     {noUser, domain.ErrNotFound},
		// Validate normally blocks this; the DB CHECK is the last defense.
		"zero quantity": {badQty, domain.ErrInvalid},
	} {
		if _, err := repo.Create(ctx, tc.r); !errors.Is(err, tc.want) {
			t.Errorf("Create with %s err = %v, want %v", name, err, tc.want)
		}
	}
	if _, err := repo.Get(ctx, 1, 12345); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get missing err = %v, want ErrNotFound", err)
	}
}

func TestPlatformDeleteWithTransactions(t *testing.T) {
	ctx := context.Background()
	pool, repo, platform, asset := seedTx(t)
	tx, err := repo.Create(ctx, txBase(t, 1, platform, asset, time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	platforms := NewPlatformRepo(pool, testCipher(t))
	if err := platforms.Delete(ctx, 1, platform); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Delete platform in use err = %v, want ErrConflict", err)
	}
	assets := NewAssetRepo(pool)
	if err := assets.Delete(ctx, asset); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Delete asset in use err = %v, want ErrConflict", err)
	}
	if err := repo.Delete(ctx, 1, tx.ID); err != nil {
		t.Fatal(err)
	}
	if err := platforms.Delete(ctx, 1, platform); err != nil {
		t.Errorf("Delete platform after its transactions: %v", err)
	}
}

func TestTransactionRepoListFilterAndOrder(t *testing.T) {
	ctx := context.Background()
	pool, repo, p1, a1 := seedTx(t)
	p2, a2 := seedPlatform(t, pool, 1), seedAsset(t, pool, "BBB")
	t0 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	mk := func(platform, asset int64, at time.Time) domain.TxRecord {
		t.Helper()
		r, err := repo.Create(ctx, txBase(t, 1, platform, asset, at))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	oldest := mk(p1, a1, t0)
	tieA := mk(p1, a2, t0.Add(time.Hour))
	tieB := mk(p2, a1, t0.Add(time.Hour)) // same executed_at as tieA: higher id first
	newest := mk(p2, a2, t0.Add(2*time.Hour))

	ids := func(f domain.TxFilter) []int64 {
		t.Helper()
		list, err := repo.List(ctx, 1, f)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int64, len(list))
		for i, r := range list {
			out[i] = r.ID
		}
		return out
	}
	for name, tc := range map[string]struct {
		f    domain.TxFilter
		want []int64
	}{
		"no filter":          {domain.TxFilter{}, []int64{newest.ID, tieB.ID, tieA.ID, oldest.ID}},
		"platform 1":         {domain.TxFilter{PlatformID: p1}, []int64{tieA.ID, oldest.ID}},
		"platform 2":         {domain.TxFilter{PlatformID: p2}, []int64{newest.ID, tieB.ID}},
		"asset 1":            {domain.TxFilter{AssetID: a1}, []int64{tieB.ID, oldest.ID}},
		"platform 2 asset 1": {domain.TxFilter{PlatformID: p2, AssetID: a1}, []int64{tieB.ID}},
		"unknown platform":   {domain.TxFilter{PlatformID: 12345}, []int64{}},
	} {
		got := ids(tc.f)
		if len(got) != len(tc.want) {
			t.Errorf("%s: ids = %v, want %v", name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: ids = %v, want %v", name, got, tc.want)
				break
			}
		}
	}
}
