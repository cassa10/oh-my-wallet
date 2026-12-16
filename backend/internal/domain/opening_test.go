package domain

import (
	"reflect"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// Fictitious data only: platform 1 is "Broker", assets 1 and 2 are AAA and BBB, and
// asset 0 stands for CCC, which is not in the catalog.
func TestReconcile(t *testing.T) {
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cost := func(s string) *decimal.Decimal { c := d(s); return &c }
	opening := func(asset int64, qty string, c *decimal.Decimal) Opening {
		return Opening{PlatformID: 1, AssetID: asset, Quantity: d(qty), AverageCost: c, CostCurrency: ARS, AsOf: asOf, Source: "balanz"}
	}
	rowOn := func(day int, ticker string, asset int64, qty, avg, market string) ImportRow {
		return ImportRow{Platform: "Broker", Ticker: ticker, PlatformID: 1, AssetID: asset, Quantity: d(qty), AverageCost: d(avg), MarketPrice: d(market), Currency: ARS, AsOf: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC)}
	}
	row := func(ticker string, asset int64, qty, avg, market string) ImportRow {
		return rowOn(1, ticker, asset, qty, avg, market)
	}
	trade := func(kind TxKind, asset int64, qty string, day int) TxRecord {
		return TxRecord{PlatformID: 1, AssetID: asset, Kind: kind, Quantity: d(qty), Price: d("5"), Currency: ARS, ExecutedAt: time.Date(2026, 12, day, 15, 0, 0, 0, time.UTC)}
	}
	held10 := []Opening{opening(1, "10", cost("4"))}
	tests := []struct {
		name     string
		openings []Opening
		txs      []TxRecord
		file     []ImportRow
		want     map[string]int // non-empty report categories and their sizes
		blocked  bool
		upserts  int
	}{
		{"C1 first load adds", nil, nil, []ImportRow{row("AAA", 1, "10", "4", "9")}, map[string]int{"added": 1}, false, 1},
		{"C2 identical re-import is unchanged", held10, nil, []ImportRow{row("AAA", 1, "10", "4", "9")}, map[string]int{"unchanged": 1}, false, 0},
		{"C2b market price alone is not a difference", held10, nil, []ImportRow{row("AAA", 1, "10", "4", "20")}, map[string]int{"unchanged": 1}, false, 0},
		{"C3 quantity change without movements replaces", held10, nil, []ImportRow{row("AAA", 1, "12", "4", "9")}, map[string]int{"replaced": 1}, false, 1},
		{"C4 later sell: file matches opening plus movements", held10, []TxRecord{trade(TxSell, 1, "3", 5)}, []ImportRow{rowOn(5, "AAA", 1, "7", "4", "9")}, map[string]int{"unchanged": 1}, false, 0},
		{"C4b file older than a later trade is unchanged", held10, []TxRecord{trade(TxSell, 1, "3", 5)}, []ImportRow{row("AAA", 1, "10", "4", "9")}, map[string]int{"unchanged": 1}, false, 0},
		{"C4c trade up to the file date counts", held10, []TxRecord{trade(TxBuy, 1, "2", 3)}, []ImportRow{rowOn(5, "AAA", 1, "12", "4", "9")}, map[string]int{"unchanged": 1}, false, 0},
		{"C5 later sell: file differs", held10, []TxRecord{trade(TxSell, 1, "3", 5)}, []ImportRow{rowOn(5, "AAA", 1, "8", "4", "9")}, map[string]int{"differences": 1}, true, 0},
		{"C6 opening missing from file is reported", []Opening{opening(1, "10", cost("4")), opening(2, "5", cost("1"))}, nil, []ImportRow{row("AAA", 1, "10", "4", "9")}, map[string]int{"unchanged": 1, "missing_in_file": 1}, false, 0},
		{"C7 unknown catalog asset blocks", nil, nil, []ImportRow{row("AAA", 1, "10", "4", "9"), row("CCC", 0, "1", "1", "1")}, map[string]int{"added": 1, "unknown": 1}, true, 1},
		{"C8 trade on the as_of day conflicts", held10, []TxRecord{trade(TxSell, 1, "1", 1)}, []ImportRow{row("AAA", 1, "9", "4", "9")}, map[string]int{"conflicts": 1}, true, 0},
		{"C8b trade on the as_of day blocks a new opening", nil, []TxRecord{trade(TxBuy, 1, "1", 1)}, []ImportRow{row("AAA", 1, "10", "4", "9")}, map[string]int{"conflicts": 1}, true, 0},
		{"C9 cost change without movements replaces", held10, nil, []ImportRow{row("AAA", 1, "10", "5", "9")}, map[string]int{"replaced": 1}, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, rep := Reconcile(tt.openings, tt.txs, tt.file)
			if got := reportSizes(rep); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("report = %v, want %v", got, tt.want)
			}
			if rep.Blocked() != tt.blocked {
				t.Errorf("Blocked() = %v, want %v", rep.Blocked(), tt.blocked)
			}
			if len(plan.Upserts) != tt.upserts {
				t.Errorf("upserts = %d, want %d", len(plan.Upserts), tt.upserts)
			}
		})
	}
}

func TestReconcileWritesOpeningAndPrice(t *testing.T) {
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	row := ImportRow{Platform: "Broker", Ticker: "AAA", PlatformID: 1, AssetID: 1, Quantity: d("10"), AverageCost: d("4"), MarketPrice: d("9"), Currency: ARS, AsOf: asOf}
	plan, _ := Reconcile(nil, nil, []ImportRow{row})
	if len(plan.Upserts) != 1 || len(plan.Prices) != 1 {
		t.Fatal(plan)
	}
	o := plan.Upserts[0]
	if o.PlatformID != 1 || o.AssetID != 1 || !o.Quantity.Equal(d("10")) || o.AverageCost == nil || !o.AverageCost.Equal(d("4")) || o.CostCurrency != ARS || !o.AsOf.Equal(asOf) {
		t.Fatal(o)
	}
	p := plan.Prices[0]
	if p.AssetID != 1 || !p.Price.Equal(d("9")) || p.Currency != ARS || !p.QuotedAt.Equal(asOf) {
		t.Fatal(p)
	}
}

// reportSizes lists the non-empty categories of r with their sizes.
func reportSizes(r Report) map[string]int {
	out := map[string]int{}
	for name, n := range map[string]int{
		"added": len(r.Added), "unchanged": len(r.Unchanged), "replaced": len(r.Replaced),
		"differences": len(r.Differences), "missing_in_file": len(r.MissingInFile),
		"unknown": len(r.Unknown), "conflicts": len(r.Conflicts),
	} {
		if n > 0 {
			out[name] = n
		}
	}
	return out
}

// A trade belongs to its Argentine day: 22:00 on Dec 1 in ART is already Dec 2 in UTC.
func TestBlocksUsesArgentineDay(t *testing.T) {
	o := Opening{PlatformID: 1, AssetID: 1, AsOf: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	at := func(s string) TxRecord {
		ts, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return TxRecord{PlatformID: 1, AssetID: 1, Kind: TxBuy, ExecutedAt: ts}
	}
	if !o.Blocks(at("2026-12-01T22:00:00-03:00")) {
		t.Error("trade on the as_of day in Argentina is not blocked")
	}
	if o.Blocks(at("2026-12-02T00:30:00-03:00")) {
		t.Error("trade on the day after as_of is blocked")
	}
}
