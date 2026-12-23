package domain

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

type Holding struct {
	PlatformID, AssetID int64
	Quantity            decimal.Decimal
	AvgCost             *decimal.Decimal
	CostCurrency        Currency
	Price               *Price
	Sales               []Sale
}

// Sale is a sell of a position: the units sold and the units left after it.
type Sale struct {
	Date      time.Time
	Quantity  decimal.Decimal
	Remaining decimal.Decimal
}
type Cash struct {
	PlatformID int64
	Currency   Currency
	Amount     decimal.Decimal
}
type Total struct{ ARS, USD *decimal.Decimal }
type Balance struct {
	Positions []Holding
	Cash      []Cash
	Totals    map[FXKind]Total
	Quotes    map[FXKind]FXQuote
}

// CalcBalance uses current quotes only. Purchases and sales never post cash implicitly.
// Each opening is the first buy lot of its position, dated as_of.
func CalcBalance(openings []Opening, rows []TxRecord, prices []Price, quotes map[FXKind]FXQuote) (Balance, error) {
	latest := map[int64]*Price{}
	for i := range prices {
		p := &prices[i]
		old := latest[p.AssetID]
		if old == nil || p.QuotedAt.After(old.QuotedAt) || p.QuotedAt.Equal(old.QuotedAt) && p.ID > old.ID {
			latest[p.AssetID] = p
		}
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b TxRecord) int { return cmp.Or(a.ExecutedAt.Compare(b.ExecutedAt), cmp.Compare(a.ID, b.ID)) })
	type key struct{ platform, asset int64 }
	type wallet struct {
		platform int64
		currency Currency
	}
	trades := map[key][]Transaction{}
	unknownCost := map[key]bool{}
	cash := map[wallet]decimal.Decimal{}
	var keys []key
	var wallets []wallet
	for _, o := range openings {
		k := key{o.PlatformID, o.AssetID}
		if trades[k] == nil {
			keys = append(keys, k)
		}
		cost := decimal.Zero // unused when the cost is unknown
		if o.AverageCost != nil {
			cost = *o.AverageCost
		}
		trades[k] = append(trades[k], Transaction{Side: Buy, Quantity: o.Quantity, Price: cost, Currency: o.CostCurrency, Date: o.AsOf})
		unknownCost[k] = o.AverageCost == nil
	}
	for _, r := range rows {
		switch r.Kind {
		case TxBuy, TxSell:
			k := key{r.PlatformID, r.AssetID}
			if trades[k] == nil {
				keys = append(keys, k)
			}
			trades[k] = append(trades[k], Transaction{Side: Side(r.Kind), Quantity: r.Quantity, Price: r.Price, Currency: r.Currency, Date: r.ExecutedAt})
		case TxDeposit, TxWithdraw, TxCoupon, TxDividend, TxFee:
			w := wallet{r.PlatformID, r.Currency}
			if _, ok := cash[w]; !ok {
				wallets = append(wallets, w)
			}
			amount := r.Quantity.Mul(r.Price)
			if r.Kind == TxWithdraw || r.Kind == TxFee {
				amount = amount.Neg()
			}
			cash[w] = cash[w].Add(amount)
		default:
			return Balance{}, ErrInvalidTransaction
		}
	}
	for k := range trades {
		slices.SortStableFunc(trades[k], func(a, b Transaction) int { return a.Date.Compare(b.Date) })
	}
	b := Balance{Totals: map[FXKind]Total{}, Quotes: quotes}
	native := map[Currency]decimal.Decimal{}
	missing := false
	for _, k := range keys {
		h, err := holding(trades[k], unknownCost[k])
		if err != nil {
			return Balance{}, fmt.Errorf("platform %d asset %d: %w", k.platform, k.asset, err)
		}
		if h.Quantity.IsZero() {
			continue
		}
		h.PlatformID, h.AssetID, h.Price = k.platform, k.asset, latest[k.asset]
		if h.Price == nil {
			missing = true
		} else {
			c := h.Price.Currency
			native[c] = native[c].Add(h.Quantity.Mul(h.Price.Price))
		}
		b.Positions = append(b.Positions, h)
	}
	for _, w := range wallets {
		b.Cash = append(b.Cash, Cash{w.platform, w.currency, cash[w]})
		native[w.currency] = native[w.currency].Add(cash[w])
	}
	for _, kind := range snapshotKinds {
		b.Totals[kind] = Total{}
		if missing {
			continue
		}
		a, u := native[ARS], native[USD]
		q, ok := quotes[kind]
		if !ok {
			var total Total
			if u.IsZero() {
				total.ARS = &a
			}
			if a.IsZero() {
				total.USD = &u
			}
			b.Totals[kind] = total
			continue
		}
		// Convert once per currency to avoid accumulating division rounding.
		ars, err := Value(Position{Quantity: a, Currency: ARS}, decimal.NewFromInt(1), q.FXRate)
		if err != nil {
			return Balance{}, err
		}
		usd, err := Value(Position{Quantity: u, Currency: USD}, decimal.NewFromInt(1), q.FXRate)
		if err != nil {
			return Balance{}, err
		}
		a, u = a.Add(usd.ARS), u.Add(ars.USD)
		b.Totals[kind] = Total{&a, &u}
	}
	return b, nil
}

// SellExceedsError is ErrSellExceedsPosition with the quantities held and asked.
type SellExceedsError struct{ Available, Requested decimal.Decimal }

func (e *SellExceedsError) Error() string {
	return fmt.Sprintf("la venta supera la posición: disponible %s, pedido %s", e.Available, e.Requested)
}

func (e *SellExceedsError) Unwrap() error { return ErrSellExceedsPosition }

// A closed lot resets the cost basis. A mixed lot, or an opening without cost that
// is still open, retains units but has no comparable average cost until fully sold.
func holding(txs []Transaction, unknownCost bool) (Holding, error) {
	var qty decimal.Decimal
	var sales []Sale
	start := 0
	for i, t := range txs {
		before := qty
		if t.Side == Buy {
			qty = qty.Add(t.Quantity)
		} else {
			qty = qty.Sub(t.Quantity)
		}
		if qty.IsNegative() {
			return Holding{}, &SellExceedsError{Available: before, Requested: t.Quantity}
		}
		if t.Side == Sell {
			sales = append(sales, Sale{Date: t.Date, Quantity: t.Quantity, Remaining: qty})
		}
		if qty.IsZero() {
			start = i + 1
		}
	}
	if unknownCost && start == 0 {
		return Holding{Quantity: qty, Sales: sales}, nil
	}
	p, err := CalcPosition(txs[start:])
	if err == ErrMixedCurrency {
		return Holding{Quantity: qty, Sales: sales}, nil
	}
	if err != nil {
		return Holding{}, err
	}
	return Holding{Quantity: p.Quantity, AvgCost: &p.AvgCost, CostCurrency: p.Currency, Sales: sales}, nil
}
