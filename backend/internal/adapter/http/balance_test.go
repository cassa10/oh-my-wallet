package http

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
	"github.com/cassa10/oh-my-wallet/backend/internal/usecase"
	"github.com/shopspring/decimal"
)

func (f *fakeTxs) List(_ context.Context, uid int64, _ domain.TxFilter) ([]domain.TxRecord, error) {
	var rows []domain.TxRecord
	for _, r := range f.rows {
		if r.UserID == uid {
			rows = append(rows, r)
		}
	}
	return rows, nil
}

func (f fakeFX) Latest(ctx context.Context, k domain.FXKind) (domain.FXQuote, error) {
	return f.At(ctx, k, time.Time{}, 0)
}

func TestBalanceEndpoint(t *testing.T) {
	s := newServer()
	one := decimal.NewFromInt(1)
	s.txs.rows[1] = domain.TxRecord{UserID: 1, PlatformID: 1, AssetID: 1, Kind: domain.TxDeposit, Quantity: one, Price: one, Currency: domain.USD, Notes: "private"}
	s.txs.rows[2] = domain.TxRecord{UserID: 2, Kind: domain.TxSell, Quantity: one, Price: one, Currency: domain.USD}
	get := func() string {
		r := s.do("GET", "/api/v1/balance?user_id=2", "")
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		return r.Body.String()
	}
	body := get()
	if strings.Contains(body, "private") || !strings.Contains(body, `"oficial":{"ars":"1000","usd":"1"}`) || !strings.Contains(body, `"mep":{"ars":null,"usd":"1"}`) {
		t.Fatal(body)
	}
	row := s.txs.rows[1]
	row.Kind = domain.TxBuy
	s.txs.rows[1] = row
	if !strings.Contains(get(), `"type":"price"`) {
		t.Fatal(get())
	}
	row.Kind = domain.TxSell
	s.txs.rows[1] = row
	if r := s.do("GET", "/api/v1/balance", ""); r.Code != 422 {
		t.Fatal(r.Code, r.Body)
	}
}

// Rows stored before the sell check can leave a sell beyond its position.
func TestBalanceSellBeyondPositionIs422(t *testing.T) {
	s := newServer()
	s.txs.rows[1] = domain.TxRecord{ID: 1, UserID: 1, PlatformID: 1, AssetID: 1, Kind: domain.TxBuy, Quantity: decimal.NewFromInt(7), Price: decimal.NewFromInt(1), Currency: domain.USD, ExecutedAt: time.Unix(1, 0)}
	s.txs.rows[2] = domain.TxRecord{ID: 2, UserID: 1, PlatformID: 1, AssetID: 1, Kind: domain.TxSell, Quantity: decimal.NewFromInt(10), Price: decimal.NewFromInt(1), Currency: domain.USD, ExecutedAt: time.Unix(2, 0)}
	r := s.do("GET", "/api/v1/balance", "")
	if r.Code != 422 || !strings.Contains(r.Body.String(), "disponible 7, pedido 10") {
		t.Fatal(r.Code, r.Body)
	}
}

func TestBalancePositionSales(t *testing.T) {
	s := newServer()
	s.txs.rows[1] = domain.TxRecord{ID: 1, UserID: 1, PlatformID: 1, AssetID: 1, Kind: domain.TxBuy, Quantity: decimal.NewFromInt(10), Price: decimal.NewFromInt(1), Currency: domain.USD, ExecutedAt: time.Unix(1, 0)}
	s.txs.rows[2] = domain.TxRecord{ID: 2, UserID: 1, PlatformID: 1, AssetID: 1, Kind: domain.TxSell, Quantity: decimal.NewFromInt(3), Price: decimal.NewFromInt(1), Currency: domain.USD, ExecutedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)}
	s.txs.rows[3] = domain.TxRecord{ID: 3, UserID: 1, PlatformID: 1, AssetID: 2, Kind: domain.TxBuy, Quantity: decimal.NewFromInt(1), Price: decimal.NewFromInt(1), Currency: domain.USD, ExecutedAt: time.Unix(1, 0)}
	r := s.do("GET", "/api/v1/balance", "")
	body := r.Body.String()
	if r.Code != 200 || !strings.Contains(body, `"sales":[{"executed_at":"2026-12-05T15:00:00Z","quantity":"3","remaining":"7"}]`) || !strings.Contains(body, `"sales":[]`) {
		t.Fatal(r.Code, body)
	}
}

func TestBalanceScopedPrice(t *testing.T) {
	s := newServer()
	one := decimal.NewFromInt(1)
	s.txs.rows[1] = domain.TxRecord{UserID: 1, PlatformID: 1, AssetID: 1, Kind: domain.TxBuy, Quantity: one, Price: one, Currency: domain.USD}
	r := s.do("POST", "/api/v1/prices", `{"asset_id":1,"price":"17.125","currency":"USD","quoted_at":"2026-01-02T00:00:00Z"}`)
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body)
	}
	r = s.do("GET", "/api/v1/balance", "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"oficial":{"ars":"17125","usd":"17.125"}`) || strings.Contains(r.Body.String(), "user_id") {
		t.Fatal(r.Code, r.Body)
	}
}

func TestBalanceIgnoresOtherUsersNewerPrice(t *testing.T) {
	one := decimal.NewFromInt(1)
	txs := &fakeTxs{rows: map[int64]domain.TxRecord{
		1: {UserID: 1, PlatformID: 1, AssetID: 1, Kind: domain.TxBuy, Quantity: one, Price: one, Currency: domain.USD},
	}}
	prices := &fakePrices{rows: map[int64]domain.Price{
		1: {ID: 1, UserID: 1, AssetID: 1, Currency: domain.USD, Price: one, QuotedAt: time.Unix(1, 0)},
		2: {ID: 2, UserID: 2, AssetID: 1, Currency: domain.USD, Price: decimal.NewFromInt(99), QuotedAt: time.Unix(2, 0)},
	}}
	p := usecase.Portfolio{Transactions: txs, Prices: prices, FX: fakeFX{}, Openings: &fakeOpenings{}}
	b, err := p.Balance(context.Background(), 1)
	if err != nil || len(b.Positions) != 1 || b.Positions[0].Price == nil || b.Positions[0].Price.ID != 1 {
		t.Fatalf("unexpected user-scoped balance: %+v, err: %v", b, err)
	}
}
