package domain

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

// Opening is the holding of one asset on one platform as of AsOf, taken from a broker
// file. It acts as the first buy lot of its position. AverageCost is nil when unknown.
type Opening struct {
	UserID       int64
	PlatformID   int64
	AssetID      int64
	Quantity     decimal.Decimal
	AverageCost  *decimal.Decimal
	CostCurrency Currency
	AsOf         time.Time
	Source       string
}

// Blocks reports whether trade t is for the same position and on or before the day of
// o.AsOf. The opening is the snapshot at as_of, so such a trade is already in it.
func (o Opening) Blocks(t TxRecord) bool {
	return (t.Kind == TxBuy || t.Kind == TxSell) && t.PlatformID == o.PlatformID && t.AssetID == o.AssetID &&
		!dayOf(t.ExecutedAt).After(dateOf(o.AsOf))
}

// argentina is the calendar of trades: a trade belongs to its local day.
var argentina = time.FixedZone("ART", -3*3600)

// dayOf is the Argentine calendar day of a timestamp.
func dayOf(t time.Time) time.Time {
	y, m, day := t.In(argentina).Date()
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

// dateOf is the calendar day of a DATE value (as_of), which has no zone to convert from.
func dateOf(t time.Time) time.Time {
	y, m, day := t.Date()
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

// ImportRow is one position of a broker file. The use case sets PlatformID and AssetID
// from the stored platform name and the catalog; zero means not found.
type ImportRow struct {
	Platform    string
	Ticker      string
	Kind        AssetKind
	Currency    Currency
	PlatformID  int64
	AssetID     int64
	Quantity    decimal.Decimal
	AverageCost decimal.Decimal
	MarketPrice decimal.Decimal
	AsOf        time.Time
}

func (r ImportRow) opening() Opening {
	cost := r.AverageCost
	return Opening{PlatformID: r.PlatformID, AssetID: r.AssetID, Quantity: r.Quantity, AverageCost: &cost, CostCurrency: r.Currency, AsOf: r.AsOf}
}

// Ref names a position in a Report. An unknown row keeps the names from the file.
type Ref struct {
	PlatformID, AssetID int64
	Platform, Ticker    string
}

// Report classifies the positions of a file. Differences, Unknown and Conflicts block
// every write; the other lists are informative. Applied is set by the use case.
type Report struct {
	Applied       bool
	Added         []Ref
	Unchanged     []Ref
	Replaced      []Ref
	Differences   []Ref
	MissingInFile []Ref
	Unknown       []Ref
	Conflicts     []Ref
}

// Blocked reports whether the report forbids any write.
func (r Report) Blocked() bool {
	return len(r.Differences) > 0 || len(r.Unknown) > 0 || len(r.Conflicts) > 0
}

// Plan is what a file writes when its report is not Blocked.
type Plan struct {
	Upserts []Opening
	Prices  []Price
}

type posKey struct{ platform, asset int64 }

// Reconcile compares a broker file with the stored openings and the recorded trades.
// It never deletes an opening: one missing from the file is only reported. Market
// prices never count as a difference.
func Reconcile(openings []Opening, txs []TxRecord, file []ImportRow) (Plan, Report) {
	stored := map[posKey]Opening{}
	for _, o := range openings {
		stored[posKey{o.PlatformID, o.AssetID}] = o
	}
	var plan Plan
	var rep Report
	inFile := map[posKey]bool{}
	platforms := map[int64]bool{}
	for _, r := range file {
		ref := Ref{r.PlatformID, r.AssetID, r.Platform, r.Ticker}
		platforms[r.PlatformID] = true
		if r.PlatformID == 0 || r.AssetID == 0 {
			rep.Unknown = append(rep.Unknown, ref)
			continue
		}
		k := posKey{r.PlatformID, r.AssetID}
		inFile[k] = true
		plan.Prices = append(plan.Prices, Price{AssetID: r.AssetID, Price: r.MarketPrice, Currency: r.Currency, QuotedAt: r.AsOf})
		o, has := stored[k]
		asOf := r.AsOf
		if has {
			asOf = o.AsOf
		}
		if slices.ContainsFunc(txs, Opening{PlatformID: r.PlatformID, AssetID: r.AssetID, AsOf: asOf}.Blocks) {
			rep.Conflicts = append(rep.Conflicts, ref)
			continue
		}
		var trades []TxRecord
		for _, t := range txs {
			if (t.Kind == TxBuy || t.Kind == TxSell) && t.PlatformID == r.PlatformID && t.AssetID == r.AssetID {
				trades = append(trades, t)
			}
		}
		switch {
		case !has:
			plan.Upserts = append(plan.Upserts, r.opening())
			rep.Added = append(rep.Added, ref)
		case len(trades) > 0:
			held := o.Quantity
			for _, t := range trades {
				// The file is a snapshot at its as_of: a later trade is not in it yet.
				if dayOf(t.ExecutedAt).After(dateOf(r.AsOf)) {
					continue
				}
				if t.Kind == TxBuy {
					held = held.Add(t.Quantity)
				} else {
					held = held.Sub(t.Quantity)
				}
			}
			if held.Equal(r.Quantity) {
				rep.Unchanged = append(rep.Unchanged, ref)
			} else {
				rep.Differences = append(rep.Differences, ref)
			}
		case o.Quantity.Equal(r.Quantity) && o.AverageCost != nil && o.AverageCost.Equal(r.AverageCost):
			rep.Unchanged = append(rep.Unchanged, ref)
		default:
			plan.Upserts = append(plan.Upserts, r.opening())
			rep.Replaced = append(rep.Replaced, ref)
		}
	}
	for _, o := range openings {
		if platforms[o.PlatformID] && !inFile[posKey{o.PlatformID, o.AssetID}] {
			rep.MissingInFile = append(rep.MissingInFile, Ref{PlatformID: o.PlatformID, AssetID: o.AssetID})
		}
	}
	return plan, rep
}
