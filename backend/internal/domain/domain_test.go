package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func tx(side Side, qty, price string) Transaction {
	return Transaction{Side: side, Quantity: d(qty), Price: d(price), Currency: ARS, Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func TestCalcPosition(t *testing.T) {
	usdBuy := tx(Buy, "1", "10")
	usdBuy.Currency = USD
	eurBuy := tx(Buy, "1", "10")
	eurBuy.Currency = "EUR"

	tests := []struct {
		name    string
		txs     []Transaction
		wantQty string
		wantAvg string
		wantErr error
	}{
		{"buy simple", []Transaction{tx(Buy, "10", "100")}, "10", "100", nil},
		{"buy + buy weighted average", []Transaction{tx(Buy, "10", "100"), tx(Buy, "30", "200")}, "40", "175", nil},
		{"sell partial keeps average", []Transaction{tx(Buy, "10", "100"), tx(Buy, "30", "200"), tx(Sell, "15", "500")}, "25", "175", nil},
		{"sell total", []Transaction{tx(Buy, "10", "100"), tx(Sell, "10", "150")}, "0", "0", nil},
		{"sell greater than position", []Transaction{tx(Buy, "10", "100"), tx(Sell, "11", "150")}, "", "", ErrSellExceedsPosition},
		{"sell without position", []Transaction{tx(Sell, "1", "150")}, "", "", ErrSellExceedsPosition},
		{"mixed currencies", []Transaction{tx(Buy, "10", "100"), usdBuy}, "", "", ErrMixedCurrency},
		{"non-positive quantity", []Transaction{tx(Buy, "0", "100")}, "", "", ErrInvalidTransaction},
		{"negative price", []Transaction{tx(Buy, "1", "-1")}, "", "", ErrInvalidTransaction},
		{"unknown side", []Transaction{tx("hold", "1", "1")}, "", "", ErrInvalidTransaction},
		{"unknown currency", []Transaction{eurBuy}, "", "", ErrInvalidTransaction},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CalcPosition(tt.txs)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if !got.Quantity.Equal(d(tt.wantQty)) || !got.AvgCost.Equal(d(tt.wantAvg)) {
				t.Errorf("got qty=%s avg=%s, want qty=%s avg=%s", got.Quantity, got.AvgCost, tt.wantQty, tt.wantAvg)
			}
		})
	}
}

func TestValue(t *testing.T) {
	fx := FXRate{Buy: d("1000"), Sell: d("1250")}

	tests := []struct {
		name    string
		pos     Position
		price   string
		fx      FXRate
		wantARS string
		wantUSD string
		wantErr error
	}{
		// ARS -> USD uses the sell rate (cost of buying USD).
		{"ARS position", Position{Quantity: d("10"), Currency: ARS}, "100", fx, "1000", "0.8", nil},
		// USD -> ARS uses the buy rate (proceeds of selling USD).
		{"USD position", Position{Quantity: d("2"), Currency: USD}, "50", fx, "100000", "100", nil},
		{"zero fx", Position{Quantity: d("2"), Currency: USD}, "50", FXRate{}, "", "", ErrInvalidFX},
		{"empty position", Position{}, "50", fx, "0", "0", nil},
		{"unknown currency", Position{Quantity: d("2"), Currency: "EUR"}, "50", fx, "", "", ErrUnknownCurrency},
		{"negative price", Position{Quantity: d("2"), Currency: USD}, "-1", fx, "", "", ErrInvalidPrice},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Value(tt.pos, d(tt.price), tt.fx)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if !got.ARS.Equal(d(tt.wantARS)) || !got.USD.Equal(d(tt.wantUSD)) {
				t.Errorf("got ars=%s usd=%s, want ars=%s usd=%s", got.ARS, got.USD, tt.wantARS, tt.wantUSD)
			}
		})
	}
}
