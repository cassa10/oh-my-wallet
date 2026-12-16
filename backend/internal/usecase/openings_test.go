package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// memOpenings scopes by userID like the real repo. err fails every call.
type memOpenings struct {
	rows    []domain.Opening
	prices  []domain.Price
	applies int // calls to Apply
	err     error
}

func (m *memOpenings) List(_ context.Context, userID int64) ([]domain.Opening, error) {
	var out []domain.Opening
	for _, o := range m.rows {
		if o.UserID == userID {
			out = append(out, o)
		}
	}
	return out, m.err
}

func (m *memOpenings) Apply(_ context.Context, userID int64, upserts []domain.Opening, prices []domain.Price) error {
	m.applies++
	if m.err != nil {
		return m.err
	}
	for _, o := range upserts {
		o.UserID = userID
		m.rows = append(m.rows, o)
	}
	m.prices = append(m.prices, prices...)
	return nil
}

var openingDay = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// importEnv has the platform "Broker" (1) and the catalog asset AAA (1), both for user 1.
func importEnv() *env {
	e := newEnv()
	e.platforms.rows[1] = domain.Platform{ID: 1, UserID: 1, Name: "Broker", Kind: domain.PlatformBrokerLocal, BaseCurrency: domain.ARS}
	e.assets.rows[1] = domain.Asset{ID: 1, Ticker: "AAA", Kind: domain.AssetStock, Currency: domain.ARS}
	return e
}

func fileRow(ticker, qty string) domain.ImportRow {
	return domain.ImportRow{Platform: "Broker", Ticker: ticker, Kind: domain.AssetStock, Currency: domain.ARS, Quantity: dec(qty), AverageCost: dec("4"), MarketPrice: dec("9"), AsOf: openingDay}
}

func TestImportOpeningsDryRunThenApply(t *testing.T) {
	ctx := context.Background()
	e := importEnv()
	rep, err := e.ImportOpenings(ctx, 1, []domain.ImportRow{fileRow("AAA", "10")}, false)
	if err != nil || len(rep.Added) != 1 || rep.Applied || e.openings.applies != 0 {
		t.Fatal(rep, err, e.openings.applies)
	}

	rep, err = e.ImportOpenings(ctx, 1, []domain.ImportRow{fileRow("AAA", "10")}, true)
	if err != nil || !rep.Applied || e.openings.applies != 1 || len(e.openings.rows) != 1 {
		t.Fatal(rep, err, e.openings.rows)
	}
	o := e.openings.rows[0]
	if o.UserID != 1 || o.PlatformID != 1 || o.AssetID != 1 || o.Source != PriceSourceBalanz || !o.AsOf.Equal(openingDay) {
		t.Fatalf("opening = %+v", o)
	}
	if len(e.openings.prices) != 1 || e.openings.prices[0].UserID != 1 || e.openings.prices[0].Source != PriceSourceBalanz {
		t.Fatalf("prices = %+v", e.openings.prices)
	}
}

func TestImportOpeningsBlockedWritesNothing(t *testing.T) {
	ctx := context.Background()
	e := importEnv()
	unknownAsset := fileRow("CCC", "1")
	rep, err := e.ImportOpenings(ctx, 1, []domain.ImportRow{fileRow("AAA", "10"), unknownAsset}, true)
	if err != nil || rep.Applied || len(rep.Unknown) != 1 || e.openings.applies != 0 {
		t.Fatal(rep, err, e.openings.applies)
	}
	unknownPlatform := fileRow("AAA", "10")
	unknownPlatform.Platform = "Other"
	rep, err = e.ImportOpenings(ctx, 1, []domain.ImportRow{unknownPlatform}, true)
	if err != nil || rep.Applied || len(rep.Unknown) != 1 || e.openings.applies != 0 {
		t.Fatal(rep, err, e.openings.applies)
	}
}

func TestImportOpeningsDifferenceWritesNothing(t *testing.T) {
	ctx := context.Background()
	e := importEnv()
	cost := dec("4")
	e.openings.rows = []domain.Opening{{UserID: 1, PlatformID: 1, AssetID: 1, Quantity: dec("10"), AverageCost: &cost, CostCurrency: domain.ARS, AsOf: openingDay}}
	sell := validTx()
	sell.UserID, sell.ID, sell.Kind, sell.Quantity, sell.Currency, sell.ExecutedAt = 1, 1, domain.TxSell, dec("3"), domain.ARS, time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	e.txs.rows[1] = sell

	rep, err := e.ImportOpenings(ctx, 1, []domain.ImportRow{fileRow("AAA", "8")}, true)
	if err != nil || rep.Applied || len(rep.Differences) != 1 || e.openings.applies != 0 {
		t.Fatal(rep, err, e.openings.applies)
	}
}

func TestBalanceIncludesOpenings(t *testing.T) {
	e := importEnv()
	e.openings.rows = []domain.Opening{{UserID: 1, PlatformID: 1, AssetID: 1, Quantity: dec("10"), CostCurrency: domain.ARS, AsOf: openingDay}}
	sell := validTx()
	sell.UserID, sell.ID, sell.Kind, sell.Quantity, sell.Currency, sell.ExecutedAt = 1, 1, domain.TxSell, dec("3"), domain.ARS, time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	e.txs.rows[1] = sell
	b, err := e.Balance(context.Background(), 1)
	if err != nil || len(b.Positions) != 1 || !b.Positions[0].Quantity.Equal(dec("7")) {
		t.Fatal(b, err)
	}
}

// A buy or sell on or before the as_of of its position's opening is refused, on create and on update.
func TestTradeOnOrBeforeOpeningConflicts(t *testing.T) {
	ctx := context.Background()
	e := importEnv()
	e.openings.rows = []domain.Opening{{UserID: 1, PlatformID: 1, AssetID: 1, Quantity: dec("10"), CostCurrency: domain.ARS, AsOf: openingDay}}
	onDay := func(day int, kind domain.TxKind) domain.TxRecord {
		r := validTx()
		r.Kind, r.Currency = kind, domain.ARS
		r.ExecutedAt = time.Date(2026, 12, day, 15, 0, 0, 0, time.UTC)
		return r
	}

	if _, err := e.CreateTransaction(ctx, 1, onDay(1, domain.TxBuy)); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("buy on as_of day err = %v, want ErrConflict", err)
	}
	if _, err := e.CreateTransaction(ctx, 1, onDay(1, domain.TxSell)); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("sell on as_of day err = %v, want ErrConflict", err)
	}
	if _, err := e.CreateTransaction(ctx, 1, onDay(1, domain.TxDeposit)); err != nil {
		t.Fatalf("deposit on as_of day err = %v, want nil", err)
	}
	created, err := e.CreateTransaction(ctx, 1, onDay(2, domain.TxBuy))
	if err != nil {
		t.Fatal(err)
	}
	created.ExecutedAt = onDay(1, domain.TxBuy).ExecutedAt
	if _, err := e.UpdateTransaction(ctx, 1, created); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("update onto as_of day err = %v, want ErrConflict", err)
	}

	// 22:00 on Dec 1 in Argentina is still Dec 1 there, though it is Dec 2 in UTC.
	night, err := time.Parse(time.RFC3339, "2026-12-01T22:00:00-03:00")
	if err != nil {
		t.Fatal(err)
	}
	late := onDay(1, domain.TxBuy)
	late.ExecutedAt = night
	if _, err := e.CreateTransaction(ctx, 1, late); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("buy at 22:00 ART on as_of day err = %v, want ErrConflict", err)
	}

	// An unknown id is not found: the conflict check does not run first.
	ghost := onDay(1, domain.TxBuy)
	ghost.ID = 999
	if _, err := e.UpdateTransaction(ctx, 1, ghost); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("update of unknown id err = %v, want ErrNotFound", err)
	}
}

func TestImportOpeningsMatchesCatalogTickerIgnoringCase(t *testing.T) {
	e := importEnv()
	e.assets.rows[1] = domain.Asset{ID: 1, Ticker: "aaa", Kind: domain.AssetStock, Currency: domain.ARS}
	rep, err := e.ImportOpenings(context.Background(), 1, []domain.ImportRow{fileRow("AAA", "10")}, false)
	if err != nil || len(rep.Added) != 1 {
		t.Fatal(rep, err)
	}
}

// Two catalog assets that share a normalized ticker make it ambiguous, like two platforms with one name.
func TestImportOpeningsAmbiguousCatalogTickerIsUnknown(t *testing.T) {
	e := importEnv()
	e.assets.rows[2] = domain.Asset{ID: 2, Ticker: " aaa", Kind: domain.AssetStock, Currency: domain.ARS}
	rep, err := e.ImportOpenings(context.Background(), 1, []domain.ImportRow{fileRow("AAA", "10")}, true)
	if err != nil || rep.Applied || len(rep.Unknown) != 1 || e.openings.applies != 0 {
		t.Fatal(rep, err, e.openings.applies)
	}
}
