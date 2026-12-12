package domain

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

type Side string

const (
	Buy  Side = "buy"
	Sell Side = "sell"
)

type Currency string

const (
	ARS Currency = "ARS"
	USD Currency = "USD"
)

var (
	ErrInvalidTransaction  = errors.New("invalid transaction")
	ErrMixedCurrency       = errors.New("mixed currencies in position")
	ErrSellExceedsPosition = errors.New("sell exceeds position")
	ErrInvalidFX           = errors.New("invalid fx rate")
	ErrInvalidPrice        = errors.New("invalid price")
	ErrUnknownCurrency     = errors.New("unknown currency")
)

// Transaction is a buy or sell of one asset. Price is per unit, in Currency.
type Transaction struct {
	Side     Side
	Quantity decimal.Decimal
	Price    decimal.Decimal
	Currency Currency
	Date     time.Time
}

// Position is the net holding of one asset. AvgCost is per unit, in Currency.
type Position struct {
	Quantity decimal.Decimal
	AvgCost  decimal.Decimal
	Currency Currency
}

// FXRate is the ARS price of 1 USD: Buy is what the market pays for USD
// (compra), Sell is what it charges (venta).
type FXRate struct {
	Buy  decimal.Decimal
	Sell decimal.Decimal
}

// Valuation is a position's market value in both currencies.
type Valuation struct {
	ARS decimal.Decimal
	USD decimal.Decimal
}

// CalcPosition folds the transactions of ONE asset into a position.
// shortcut: txs are applied in the given order (caller sorts by Date) and
// AvgCost is rounded to decimal.DivisionPrecision; revisit if either bites.
func CalcPosition(txs []Transaction) (Position, error) {
	var p Position
	for _, t := range txs {
		if !t.Quantity.IsPositive() || t.Price.IsNegative() ||
			(t.Side != Buy && t.Side != Sell) || (t.Currency != ARS && t.Currency != USD) {
			return Position{}, ErrInvalidTransaction
		}
		if p.Currency == "" {
			p.Currency = t.Currency
		} else if p.Currency != t.Currency {
			return Position{}, ErrMixedCurrency
		}
		if t.Side == Buy {
			cost := p.Quantity.Mul(p.AvgCost).Add(t.Quantity.Mul(t.Price))
			p.Quantity = p.Quantity.Add(t.Quantity)
			p.AvgCost = cost.Div(p.Quantity)
			continue
		}
		if t.Quantity.GreaterThan(p.Quantity) {
			return Position{}, ErrSellExceedsPosition
		}
		p.Quantity = p.Quantity.Sub(t.Quantity)
		if p.Quantity.IsZero() {
			p.AvgCost = decimal.Zero
		}
	}
	return p, nil
}

// Value prices a position at price (per unit, in the position's currency).
// USD to ARS uses fx.Buy; ARS to USD uses fx.Sell.
func Value(p Position, price decimal.Decimal, fx FXRate) (Valuation, error) {
	if !fx.Buy.IsPositive() || !fx.Sell.IsPositive() {
		return Valuation{}, ErrInvalidFX
	}
	if price.IsNegative() {
		return Valuation{}, ErrInvalidPrice
	}
	v := p.Quantity.Mul(price)
	switch p.Currency {
	case USD:
		return Valuation{ARS: v.Mul(fx.Buy), USD: v}, nil
	case ARS:
		return Valuation{ARS: v, USD: v.Div(fx.Sell)}, nil
	case "":
		if p.Quantity.IsZero() {
			return Valuation{}, nil
		}
	}
	return Valuation{}, ErrUnknownCurrency
}
