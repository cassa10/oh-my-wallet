package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// In-memory repos. Each scopes by userID like the real ones: a row of another
// user is ErrNotFound. err, when set, fails every call.

type memPlatforms struct {
	rows map[int64]domain.Platform
	next int64
	err  error
}

func (m *memPlatforms) Create(_ context.Context, p domain.Platform) (domain.Platform, error) {
	if m.err != nil {
		return domain.Platform{}, m.err
	}
	m.next++
	p.ID = m.next
	m.rows[p.ID] = p
	return p, nil
}

func (m *memPlatforms) Get(_ context.Context, userID, id int64) (domain.Platform, error) {
	p, ok := m.rows[id]
	if m.err != nil || !ok || p.UserID != userID {
		return domain.Platform{}, errOr(m.err)
	}
	return p, nil
}

func (m *memPlatforms) List(_ context.Context, userID int64) ([]domain.Platform, error) {
	var out []domain.Platform
	for _, p := range m.rows {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	return out, m.err
}

func (m *memPlatforms) Update(_ context.Context, p domain.Platform) error {
	if cur, ok := m.rows[p.ID]; m.err != nil || !ok || cur.UserID != p.UserID {
		return errOr(m.err)
	}
	m.rows[p.ID] = p
	return nil
}

func (m *memPlatforms) Delete(_ context.Context, userID, id int64) error {
	if cur, ok := m.rows[id]; m.err != nil || !ok || cur.UserID != userID {
		return errOr(m.err)
	}
	delete(m.rows, id)
	return nil
}

// errOr returns err, or ErrNotFound when err is nil.
func errOr(err error) error {
	if err != nil {
		return err
	}
	return domain.ErrNotFound
}

type memAssets struct {
	rows map[int64]domain.Asset
	next int64
	err  error
}

func (m *memAssets) Create(_ context.Context, a domain.Asset) (domain.Asset, error) {
	if m.err != nil {
		return domain.Asset{}, m.err
	}
	m.next++
	a.ID = m.next
	m.rows[a.ID] = a
	return a, nil
}

func (m *memAssets) Get(_ context.Context, id int64) (domain.Asset, error) {
	a, ok := m.rows[id]
	if m.err != nil || !ok {
		return domain.Asset{}, errOr(m.err)
	}
	return a, nil
}

func (m *memAssets) List(context.Context) ([]domain.Asset, error) {
	var out []domain.Asset
	for _, a := range m.rows {
		out = append(out, a)
	}
	return out, m.err
}

func (m *memAssets) Update(_ context.Context, a domain.Asset) error {
	if _, ok := m.rows[a.ID]; m.err != nil || !ok {
		return errOr(m.err)
	}
	m.rows[a.ID] = a
	return nil
}

func (m *memAssets) Delete(_ context.Context, id int64) error {
	if _, ok := m.rows[id]; m.err != nil || !ok {
		return errOr(m.err)
	}
	delete(m.rows, id)
	return nil
}

type memTxs struct {
	rows      map[int64]domain.TxRecord
	next      int64
	err       error
	updateErr error // fails Update only
	updates   int   // calls to Update
}

func (m *memTxs) Create(_ context.Context, r domain.TxRecord) (domain.TxRecord, error) {
	if m.err != nil {
		return domain.TxRecord{}, m.err
	}
	m.next++
	r.ID = m.next
	m.rows[r.ID] = r
	return r, nil
}

func (m *memTxs) Get(_ context.Context, userID, id int64) (domain.TxRecord, error) {
	r, ok := m.rows[id]
	if m.err != nil || !ok || r.UserID != userID {
		return domain.TxRecord{}, errOr(m.err)
	}
	return r, nil
}

func (m *memTxs) List(_ context.Context, userID int64, f domain.TxFilter) ([]domain.TxRecord, error) {
	var out []domain.TxRecord
	for _, r := range m.rows {
		if r.UserID == userID && (f.PlatformID == 0 || r.PlatformID == f.PlatformID) && (f.AssetID == 0 || r.AssetID == f.AssetID) {
			out = append(out, r)
		}
	}
	return out, m.err
}

func (m *memTxs) Update(_ context.Context, r domain.TxRecord) error {
	m.updates++
	if m.updateErr != nil {
		return m.updateErr
	}
	if cur, ok := m.rows[r.ID]; m.err != nil || !ok || cur.UserID != r.UserID {
		return errOr(m.err)
	}
	m.rows[r.ID] = r
	return nil
}

func (m *memTxs) Delete(_ context.Context, userID, id int64) error {
	if cur, ok := m.rows[id]; m.err != nil || !ok || cur.UserID != userID {
		return errOr(m.err)
	}
	delete(m.rows, id)
	return nil
}

type memPrices struct {
	rows map[int64]domain.Price
	next int64
	err  error
}

func (m *memPrices) Create(_ context.Context, p domain.Price) (domain.Price, error) {
	if m.err != nil {
		return domain.Price{}, m.err
	}
	m.next++
	p.ID = m.next
	m.rows[p.ID] = p
	return p, nil
}

func (m *memPrices) Get(_ context.Context, userID, id int64) (domain.Price, error) {
	p, ok := m.rows[id]
	if m.err != nil || !ok || p.UserID != userID {
		return domain.Price{}, errOr(m.err)
	}
	return p, nil
}

func (m *memPrices) List(_ context.Context, userID, assetID int64) ([]domain.Price, error) {
	var out []domain.Price
	for _, p := range m.rows {
		if p.UserID == userID && (assetID == 0 || p.AssetID == assetID) {
			out = append(out, p)
		}
	}
	return out, m.err
}

func (m *memPrices) Update(_ context.Context, p domain.Price) error {
	if cur, ok := m.rows[p.ID]; m.err != nil || !ok || cur.UserID != p.UserID {
		return errOr(m.err)
	}
	m.rows[p.ID] = p
	return nil
}

func (m *memPrices) Delete(_ context.Context, userID, id int64) error {
	if cur, ok := m.rows[id]; m.err != nil || !ok || cur.UserID != userID {
		return errOr(m.err)
	}
	delete(m.rows, id)
	return nil
}

// memFX serves quotes by kind and records the arguments of the last At call.
// A kind in errs fails with that error; a kind missing from quotes is ErrNotFound.
type memFX struct {
	quotes map[domain.FXKind]domain.FXQuote
	errs   map[domain.FXKind]error
	atArgs []fxAtCall
}

type fxAtCall struct {
	kind   domain.FXKind
	at     time.Time
	maxAge time.Duration
}

func (m *memFX) Save(context.Context, domain.FXQuote) error { return nil }

func (m *memFX) Latest(context.Context, domain.FXKind) (domain.FXQuote, error) {
	return domain.FXQuote{}, domain.ErrNotFound
}

func (m *memFX) At(_ context.Context, kind domain.FXKind, at time.Time, maxAge time.Duration) (domain.FXQuote, error) {
	m.atArgs = append(m.atArgs, fxAtCall{kind, at, maxAge})
	if err := m.errs[kind]; err != nil {
		return domain.FXQuote{}, err
	}
	q, ok := m.quotes[kind]
	if !ok {
		return domain.FXQuote{}, domain.ErrNotFound
	}
	return q, nil
}

type env struct {
	*Portfolio
	platforms *memPlatforms
	assets    *memAssets
	txs       *memTxs
	prices    *memPrices
	fx        *memFX
	openings  *memOpenings
}

func newEnv() *env {
	e := &env{
		platforms: &memPlatforms{rows: map[int64]domain.Platform{}},
		assets:    &memAssets{rows: map[int64]domain.Asset{}},
		txs:       &memTxs{rows: map[int64]domain.TxRecord{}},
		prices:    &memPrices{rows: map[int64]domain.Price{}},
		fx:        &memFX{quotes: map[domain.FXKind]domain.FXQuote{}, errs: map[domain.FXKind]error{}},
		openings:  &memOpenings{},
	}
	e.Portfolio = &Portfolio{Platforms: e.platforms, Assets: e.assets, Transactions: e.txs, Prices: e.prices, FX: e.fx, Openings: e.openings}
	return e
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func fxQuote(kind domain.FXKind, buy, sell, source string) domain.FXQuote {
	return domain.FXQuote{Kind: kind, FXRate: domain.FXRate{Buy: dec(buy), Sell: dec(sell)}, Source: source}
}

func validPlatform() domain.Platform {
	return domain.Platform{Name: "IOL", Kind: domain.PlatformBrokerLocal, BaseCurrency: domain.ARS}
}

func validTx() domain.TxRecord {
	return domain.TxRecord{
		PlatformID: 1, AssetID: 1, Kind: domain.TxBuy, Quantity: dec("10"), Price: dec("5"),
		Currency: domain.USD, ExecutedAt: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC),
	}
}

func TestPlatformUserIDComesFromCaller(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	in := validPlatform()
	in.UserID = 99 // as if it came from the request body

	got, err := e.CreatePlatform(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != 1 || e.platforms.rows[got.ID].UserID != 1 {
		t.Fatalf("create: user = %d (stored %d), want 1", got.UserID, e.platforms.rows[got.ID].UserID)
	}

	in.ID, in.UserID, in.Name = got.ID, 99, "IOL 2"
	upd, err := e.UpdatePlatform(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if upd.UserID != 1 || e.platforms.rows[got.ID].UserID != 1 || e.platforms.rows[got.ID].Name != "IOL 2" {
		t.Fatalf("update: returned %+v, stored %+v", upd, e.platforms.rows[got.ID])
	}
}

func TestPlatformScopedByUser(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	p, err := e.CreatePlatform(ctx, 1, validPlatform())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.GetPlatform(ctx, 2, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("get as user 2: err = %v, want ErrNotFound", err)
	}
	if l, err := e.ListPlatforms(ctx, 2); err != nil || len(l) != 0 {
		t.Errorf("list as user 2 = %v, %v, want empty", l, err)
	}
	if _, err := e.UpdatePlatform(ctx, 2, p); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("update as user 2: err = %v, want ErrNotFound", err)
	}
	if err := e.DeletePlatform(ctx, 2, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("delete as user 2: err = %v, want ErrNotFound", err)
	}
	if err := e.DeletePlatform(ctx, 1, p.ID); err != nil {
		t.Errorf("delete as user 1: %v", err)
	}
}

func TestInvalidInputIsRejectedBeforeThePort(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	e.platforms.err, e.assets.err, e.txs.err, e.prices.err = errBoom, errBoom, errBoom, errBoom // reaching a repo would show errBoom

	tests := map[string]func() error{
		"platform": func() error { _, err := e.CreatePlatform(ctx, 1, domain.Platform{}); return err },
		"asset":    func() error { _, err := e.CreateAsset(ctx, domain.Asset{}); return err },
		"tx":       func() error { _, err := e.CreateTransaction(ctx, 1, domain.TxRecord{}); return err },
		"price":    func() error { _, err := e.CreatePrice(ctx, 1, domain.Price{}); return err },
		"platform update": func() error {
			_, err := e.UpdatePlatform(ctx, 1, domain.Platform{ID: 1})
			return err
		},
		"asset update": func() error { _, err := e.UpdateAsset(ctx, domain.Asset{ID: 1}); return err },
		"tx update":    func() error { _, err := e.UpdateTransaction(ctx, 1, domain.TxRecord{ID: 1}); return err },
		"price update": func() error { _, err := e.UpdatePrice(ctx, 1, domain.Price{ID: 1}); return err },
	}
	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
	if len(e.fx.atArgs) != 0 {
		t.Errorf("fx looked up %d times for an invalid transaction", len(e.fx.atArgs))
	}
}

func TestRepoErrorsPropagate(t *testing.T) {
	ctx := context.Background()
	for _, want := range []error{domain.ErrNotFound, domain.ErrConflict, domain.ErrInvalid, errBoom} {
		e := newEnv()
		e.platforms.err, e.assets.err, e.txs.err, e.prices.err = want, want, want, want
		calls := map[string]func() error{
			"platform create": func() error { _, err := e.CreatePlatform(ctx, 1, validPlatform()); return err },
			"platform get":    func() error { _, err := e.GetPlatform(ctx, 1, 1); return err },
			"platform list":   func() error { _, err := e.ListPlatforms(ctx, 1); return err },
			"platform delete": func() error { return e.DeletePlatform(ctx, 1, 1) },
			"asset create": func() error {
				_, err := e.CreateAsset(ctx, domain.Asset{Ticker: "AAPL", Kind: domain.AssetStock, Currency: domain.USD})
				return err
			},
			"asset delete": func() error { return e.DeleteAsset(ctx, 1) },
			"tx create":    func() error { _, err := e.CreateTransaction(ctx, 1, validTx()); return err },
			"tx update (get fails)": func() error {
				r := validTx()
				r.ID = 1
				_, err := e.UpdateTransaction(ctx, 1, r)
				return err
			},
			// Its own env: the row exists and only the repo Update fails, so Get passes and the error comes from Update.
			"tx update (repo update fails)": func() error {
				e := newEnv()
				e.txs.rows[1] = domain.TxRecord{ID: 1, UserID: 1}
				e.txs.updateErr = want
				r := validTx()
				r.ID = 1
				_, err := e.UpdateTransaction(ctx, 1, r)
				return err
			},
			"tx delete":    func() error { return e.DeleteTransaction(ctx, 1, 1) },
			"price delete": func() error { return e.DeletePrice(ctx, 1, 1) },
		}
		for name, call := range calls {
			if err := call(); !errors.Is(err, want) {
				t.Errorf("%s: err = %v, want %v", name, err, want)
			}
		}
	}
}

func TestAssetIsGlobal(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	a, err := e.CreateAsset(ctx, domain.Asset{Ticker: "GGAL", Kind: domain.AssetCedear, Currency: domain.ARS, CedearRatio: dec("10")})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.GetAsset(ctx, a.ID); err != nil || got.Ticker != "GGAL" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	a.Ticker = "YPF"
	if _, err := e.UpdateAsset(ctx, a); err != nil {
		t.Fatal(err)
	}
	if l, err := e.ListAssets(ctx); err != nil || len(l) != 1 || l[0].Ticker != "YPF" {
		t.Fatalf("list = %+v, %v", l, err)
	}
	if err := e.DeleteAsset(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.GetAsset(ctx, a.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("get after delete: err = %v, want ErrNotFound", err)
	}
}

func TestCreateAssetNormalizesCedearRatio(t *testing.T) {
	e := newEnv()
	got, err := e.CreateAsset(context.Background(), domain.Asset{Ticker: "AAPL", Kind: domain.AssetStock, Currency: domain.USD, CedearRatio: dec("5")})
	if err != nil {
		t.Fatal(err)
	}
	if !got.CedearRatio.IsZero() || !e.assets.rows[got.ID].CedearRatio.IsZero() {
		t.Errorf("stock ratio: returned %s, stored %s, want 0 for both", got.CedearRatio, e.assets.rows[got.ID].CedearRatio)
	}
}

func TestUpdateAssetNormalizesCedearRatio(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	stock, err := e.CreateAsset(ctx, domain.Asset{Ticker: "AAPL", Kind: domain.AssetStock, Currency: domain.USD})
	if err != nil {
		t.Fatal(err)
	}
	cedear, err := e.CreateAsset(ctx, domain.Asset{Ticker: "GGAL", Kind: domain.AssetCedear, Currency: domain.ARS, CedearRatio: dec("10")})
	if err != nil {
		t.Fatal(err)
	}

	stock.CedearRatio = dec("5")
	got, err := e.UpdateAsset(ctx, stock)
	if err != nil {
		t.Fatal(err)
	}
	if !got.CedearRatio.IsZero() || !e.assets.rows[stock.ID].CedearRatio.IsZero() {
		t.Errorf("stock ratio: returned %s, stored %s, want 0 for both", got.CedearRatio, e.assets.rows[stock.ID].CedearRatio)
	}

	cedear.CedearRatio = dec("20")
	got, err = e.UpdateAsset(ctx, cedear)
	if err != nil {
		t.Fatal(err)
	}
	if !got.CedearRatio.Equal(dec("20")) || !e.assets.rows[cedear.ID].CedearRatio.Equal(dec("20")) {
		t.Errorf("cedear ratio: returned %s, stored %s, want 20 for both", got.CedearRatio, e.assets.rows[cedear.ID].CedearRatio)
	}
}

func TestCreateTransactionFillsSnapshotFromDB(t *testing.T) {
	e := newEnv()
	e.fx.quotes[domain.FXOficial] = fxQuote(domain.FXOficial, "1000", "1050", "mock")
	e.fx.quotes[domain.FXMEP] = fxQuote(domain.FXMEP, "1100", "1120", "mock")
	// ccl and cripto have no quote: they stay absent, no error.
	in := validTx()
	in.UserID = 99

	got, err := e.CreateTransaction(context.Background(), 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != 1 {
		t.Errorf("user = %d, want 1", got.UserID)
	}
	if len(got.FX) != 2 || !got.FX[domain.FXOficial].Sell.Equal(dec("1050")) || got.FX[domain.FXMEP].Source != "mock" {
		t.Errorf("fx = %+v, want oficial and mep only", got.FX)
	}
	if len(e.fx.atArgs) != 4 {
		t.Fatalf("fx lookups = %d, want 4 (one per kind)", len(e.fx.atArgs))
	}
	for _, c := range e.fx.atArgs {
		if !c.at.Equal(in.ExecutedAt) || c.maxAge != domain.DefaultFXMaxAge {
			t.Errorf("lookup %+v, want at = executed_at and DefaultFXMaxAge", c)
		}
	}
}

func TestCreateTransactionExplicitFXWins(t *testing.T) {
	e := newEnv()
	e.fx.quotes[domain.FXOficial] = fxQuote(domain.FXOficial, "1000", "1050", "mock")
	e.fx.quotes[domain.FXMEP] = fxQuote(domain.FXMEP, "1100", "1120", "mock")
	in := validTx()
	in.FX = domain.FXSnapshot{domain.FXMEP: {Buy: dec("1"), Sell: dec("2"), Source: "me"}}

	got, err := e.CreateTransaction(context.Background(), 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if p := got.FX[domain.FXMEP]; !p.Sell.Equal(dec("2")) || p.Source != "me" {
		t.Errorf("mep = %+v, want the explicit point", p)
	}
	if p := got.FX[domain.FXOficial]; !p.Sell.Equal(dec("1050")) {
		t.Errorf("oficial = %+v, want the DB quote", p)
	}
}

func TestCreateTransactionFXLookupError(t *testing.T) {
	e := newEnv()
	e.fx.errs[domain.FXCCL] = errBoom

	_, err := e.CreateTransaction(context.Background(), 1, validTx())
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want errBoom", err)
	}
	if len(e.txs.rows) != 0 {
		t.Error("transaction stored despite the FX error")
	}
}

func TestUpdateTransactionKeepsSnapshot(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	e.fx.quotes[domain.FXOficial] = fxQuote(domain.FXOficial, "1000", "1050", "old")
	created, err := e.CreateTransaction(ctx, 1, validTx())
	if err != nil {
		t.Fatal(err)
	}
	// The DB gets newer quotes (and a kind that was absent) after the transaction.
	e.fx.quotes[domain.FXOficial] = fxQuote(domain.FXOficial, "2000", "2100", "new")
	e.fx.quotes[domain.FXCCL] = fxQuote(domain.FXCCL, "2200", "2300", "new")
	e.fx.atArgs = nil

	edit := validTx()
	edit.ID = created.ID
	edit.UserID = 99
	edit.Quantity = dec("25")
	got, err := e.UpdateTransaction(ctx, 1, edit)
	if err != nil {
		t.Fatal(err)
	}
	stored := e.txs.rows[created.ID]
	if !stored.Quantity.Equal(dec("25")) || stored.UserID != 1 {
		t.Errorf("stored = %+v, want quantity 25 and user 1", stored)
	}
	if len(stored.FX) != 1 || !stored.FX[domain.FXOficial].Sell.Equal(dec("1050")) || stored.FX[domain.FXOficial].Source != "old" {
		t.Errorf("stored fx = %+v, want the original oficial only", stored.FX)
	}
	if len(got.FX) != 1 || got.FX[domain.FXOficial].Source != "old" {
		t.Errorf("returned fx = %+v, want the original oficial only", got.FX)
	}
	if len(e.fx.atArgs) != 0 {
		t.Errorf("update looked up FX %d times, want 0", len(e.fx.atArgs))
	}
}

func TestUpdateTransactionExplicitFXOverridesPerKind(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	e.fx.quotes[domain.FXOficial] = fxQuote(domain.FXOficial, "1000", "1050", "old")
	e.fx.quotes[domain.FXMEP] = fxQuote(domain.FXMEP, "1100", "1120", "old")
	created, err := e.CreateTransaction(ctx, 1, validTx())
	if err != nil {
		t.Fatal(err)
	}

	edit := validTx()
	edit.ID = created.ID
	edit.FX = domain.FXSnapshot{domain.FXMEP: {Buy: dec("3"), Sell: dec("4"), Source: "me"}}
	got, err := e.UpdateTransaction(ctx, 1, edit)
	if err != nil {
		t.Fatal(err)
	}
	if p := got.FX[domain.FXMEP]; !p.Sell.Equal(dec("4")) || p.Source != "me" {
		t.Errorf("mep = %+v, want the explicit point", p)
	}
	if p := got.FX[domain.FXOficial]; p.Source != "old" {
		t.Errorf("oficial = %+v, want the stored point", p)
	}
	if e.txs.rows[created.ID].FX[domain.FXMEP].Source != "me" {
		t.Error("explicit point not stored")
	}
}

// A partial explicit FX point must fail before the repo, not be completed from the stored one.
func TestUpdateTransactionInvalidFXNeverReachesRepo(t *testing.T) {
	tests := map[string]domain.FXPoint{
		"buy without sell": {Buy: dec("1100"), Source: "me"},
		"sell without buy": {Sell: dec("1110"), Source: "me"},
		"empty source":     {Buy: dec("1100"), Sell: dec("1110")},
	}
	for name, point := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv()
			ctx := context.Background()
			created, err := e.CreateTransaction(ctx, 1, validTx())
			if err != nil {
				t.Fatal(err)
			}
			edit := validTx()
			edit.ID = created.ID
			edit.Quantity = dec("99")
			edit.FX = domain.FXSnapshot{domain.FXMEP: point}

			if _, err := e.UpdateTransaction(ctx, 1, edit); !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if e.txs.updates != 0 {
				t.Errorf("repo Update called %d times, want 0", e.txs.updates)
			}
			if !e.txs.rows[created.ID].Quantity.Equal(dec("10")) {
				t.Errorf("stored quantity = %s, want it untouched (10)", e.txs.rows[created.ID].Quantity)
			}
		})
	}
}

func TestUpdateTransactionNotFound(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	created, err := e.CreateTransaction(ctx, 1, validTx())
	if err != nil {
		t.Fatal(err)
	}
	edit := validTx()
	edit.ID = created.ID
	if _, err := e.UpdateTransaction(ctx, 2, edit); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("other user: err = %v, want ErrNotFound", err)
	}
	edit.ID = 404
	if _, err := e.UpdateTransaction(ctx, 1, edit); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing id: err = %v, want ErrNotFound", err)
	}
}

func TestListTransactionsFilters(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	for _, platformID := range []int64{1, 1, 2} {
		r := validTx()
		r.PlatformID = platformID
		if _, err := e.CreateTransaction(ctx, 1, r); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := e.ListTransactions(ctx, 1, domain.TxFilter{}); err != nil || len(l) != 3 {
		t.Errorf("all = %d, %v, want 3", len(l), err)
	}
	if l, err := e.ListTransactions(ctx, 1, domain.TxFilter{PlatformID: 2}); err != nil || len(l) != 1 {
		t.Errorf("platform 2 = %d, %v, want 1", len(l), err)
	}
	if l, err := e.ListTransactions(ctx, 2, domain.TxFilter{}); err != nil || len(l) != 0 {
		t.Errorf("user 2 = %d, %v, want 0", len(l), err)
	}
}

func TestPriceSourceIsAlwaysManual(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	in := domain.Price{
		AssetID: 1, Price: dec("12.5"), Currency: domain.USD, Source: "hacker",
		QuotedAt: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), UserID: 99,
	}
	got, err := e.CreatePrice(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "manual" || got.UserID != 1 || e.prices.rows[got.ID].Source != "manual" {
		t.Fatalf("create: %+v, want source manual and user 1", got)
	}

	in.ID, in.Source, in.Price = got.ID, "other", dec("13")
	upd, err := e.UpdatePrice(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if upd.Source != "manual" || e.prices.rows[got.ID].Source != "manual" || !e.prices.rows[got.ID].Price.Equal(dec("13")) {
		t.Fatalf("update: %+v, stored %+v", upd, e.prices.rows[got.ID])
	}

	if p, err := e.GetPrice(ctx, 1, got.ID); err != nil || p.ID != got.ID {
		t.Errorf("get = %+v, %v", p, err)
	}
	if l, err := e.ListPrices(ctx, 1, 1); err != nil || len(l) != 1 {
		t.Errorf("list = %v, %v, want 1", l, err)
	}
	if err := e.DeletePrice(ctx, 1, got.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// tradeOf is a trade of platform 1 and asset 1 on a day of May 2026.
func tradeOf(kind domain.TxKind, qty string, day int) domain.TxRecord {
	r := validTx()
	r.Kind, r.Quantity, r.ExecutedAt = kind, dec(qty), time.Date(2026, 5, day, 12, 0, 0, 0, time.UTC)
	return r
}

func TestCreateSellIsCheckedAgainstPosition(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxBuy, "7", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "10", 2)); !errors.Is(err, domain.ErrSellExceedsPosition) {
		t.Fatalf("sell 10 of 7: err = %v, want ErrSellExceedsPosition", err)
	}
	if len(e.txs.rows) != 1 {
		t.Fatalf("stored %d rows after the rejected sell, want 1", len(e.txs.rows))
	}
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "7", 2)); err != nil {
		t.Fatalf("sell 7 of 7: %v", err)
	}
}

// The stored row gets the largest id, so a sell at the executed_at of its buy comes after it.
func TestCreateSellAtSameTimeAsBuy(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxBuy, "10", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "10", 1)); err != nil {
		t.Fatalf("sell at the executed_at of its buy: %v", err)
	}
}

func TestUpdateSellIsCheckedAgainstPosition(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxBuy, "7", 1)); err != nil {
		t.Fatal(err)
	}
	sell, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "5", 2))
	if err != nil {
		t.Fatal(err)
	}
	edit := sell
	edit.Quantity = dec("10")
	if _, err := e.UpdateTransaction(ctx, 1, edit); !errors.Is(err, domain.ErrSellExceedsPosition) {
		t.Fatalf("update sell to 10 of 7: err = %v, want ErrSellExceedsPosition", err)
	}
	if !e.txs.rows[sell.ID].Quantity.Equal(dec("5")) {
		t.Fatalf("stored quantity = %s, want 5", e.txs.rows[sell.ID].Quantity)
	}
}

func TestUpdateBuyLeavingSellIsRejected(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	buy, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxBuy, "7", 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "7", 2)); err != nil {
		t.Fatal(err)
	}
	moved := buy
	moved.AssetID = 2
	if _, err := e.UpdateTransaction(ctx, 1, moved); !errors.Is(err, domain.ErrSellExceedsPosition) {
		t.Fatalf("move the buy to asset 2: err = %v, want ErrSellExceedsPosition", err)
	}
	turned := buy
	turned.Kind = domain.TxDeposit
	if _, err := e.UpdateTransaction(ctx, 1, turned); !errors.Is(err, domain.ErrSellExceedsPosition) {
		t.Fatalf("turn the buy into a deposit: err = %v, want ErrSellExceedsPosition", err)
	}
	if stored := e.txs.rows[buy.ID]; stored.AssetID != 1 || stored.Kind != domain.TxBuy {
		t.Fatalf("stored %+v after the rejected updates, want the buy untouched", stored)
	}
}

func TestDeleteBuyLeavingSellIsRejected(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	buy, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxBuy, "7", 1))
	if err != nil {
		t.Fatal(err)
	}
	sell, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "7", 2))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteTransaction(ctx, 1, buy.ID); !errors.Is(err, domain.ErrSellExceedsPosition) {
		t.Fatalf("delete the buy: err = %v, want ErrSellExceedsPosition", err)
	}
	if _, ok := e.txs.rows[buy.ID]; !ok {
		t.Fatal("buy deleted despite the rejection")
	}
	if err := e.DeleteTransaction(ctx, 1, sell.ID); err != nil {
		t.Fatalf("delete the sell: %v", err)
	}
	if err := e.DeleteTransaction(ctx, 1, buy.ID); err != nil {
		t.Fatalf("delete the buy after its sell: %v", err)
	}
}

func TestOpeningIsTheFirstLotOfThePosition(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	e.openings.rows = []domain.Opening{{
		UserID: 1, PlatformID: 1, AssetID: 1, Quantity: dec("5"), CostCurrency: domain.USD,
		AsOf: time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC),
	}}
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "6", 1)); !errors.Is(err, domain.ErrSellExceedsPosition) {
		t.Fatalf("sell 6 of an opening of 5: err = %v, want ErrSellExceedsPosition", err)
	}
	if _, err := e.CreateTransaction(ctx, 1, tradeOf(domain.TxSell, "5", 1)); err != nil {
		t.Fatalf("sell 5 of an opening of 5: %v", err)
	}
}
