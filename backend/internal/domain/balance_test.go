package domain

import (
	"errors"
	"testing"
	"time"
)

func TestBalance(t *testing.T) {
	fx := map[FXKind]FXQuote{}
	for i, k := range snapshotKinds {
		fx[k] = FXQuote{Kind: k, FXRate: FXRate{Buy: d([]string{"1000", "1100", "1200", "1300"}[i]), Sell: d("1250")}}
	}
	calc := func(rows []TxRecord, p []Price) Balance {
		t.Helper()
		b, e := CalcBalance(nil, rows, p, fx)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	check := func(b Balance, k FXKind, a, u string) {
		t.Helper()
		v := b.Totals[k]
		if (v.ARS == nil) != (a == "") || (v.USD == nil) != (u == "") || a != "" && !v.ARS.Equal(d(a)) || u != "" && !v.USD.Equal(d(u)) {
			t.Fatalf("%s got %v %v want %s %s", k, v.ARS, v.USD, a, u)
		}
	}
	check(calc(nil, nil), FXMEP, "0", "0")
	row := func(id, platform int64, k TxKind, q, p string, c Currency) TxRecord {
		return TxRecord{ID: id, PlatformID: platform, AssetID: 1, Kind: k, Quantity: d(q), Price: d(p), Currency: c, ExecutedAt: time.Unix(1, 0)}
	}
	rows := []TxRecord{row(3, 1, TxSell, "1", "100", ARS), row(2, 1, TxBuy, "2", "30", ARS), row(1, 1, TxBuy, "2", "10", ARS), row(4, 2, TxBuy, "1", "5", USD)}
	prices := []Price{{AssetID: 1, Price: d("125"), Currency: ARS, ID: 2}, {AssetID: 1, Price: d("22"), Currency: USD, ID: 1}}
	b := calc(rows, prices)
	if len(b.Positions) != 2 || !b.Positions[0].AvgCost.Equal(d("20")) || len(b.Cash) != 0 {
		t.Fatal(b)
	}
	check(b, FXMEP, "500", "0.4")
	check(calc(rows, nil), FXMEP, "", "")
	if _, err := CalcBalance(nil, rows[:1], nil, fx); !errors.Is(err, ErrSellExceedsPosition) {
		t.Fatal(err)
	}
	if len(calc(append(rows, row(5, 1, TxSell, "3", "1", ARS)), prices).Positions) != 1 {
		t.Fatal("closed position")
	}
	mixed := calc(append(rows, row(5, 1, TxBuy, "1", "1", USD)), prices)
	if mixed.Positions[0].AvgCost != nil {
		t.Fatal("mixed cost")
	}
	check(mixed, FXMEP, "625", "0.5")
	cash := []TxRecord{row(1, 1, TxDeposit, "2", "5", USD), row(2, 1, TxWithdraw, "1", "4", USD), row(3, 1, TxDividend, "2", "2", USD), row(4, 1, TxCoupon, "1", "1", USD), row(5, 2, TxFee, "1", "125", ARS)}
	b = calc(cash, nil)
	for i, k := range snapshotKinds {
		check(b, k, []string{"10875", "11975", "13075", "14175"}[i], "10.9")
	}
	delete(fx, FXMEP)
	check(calc(cash[:1], nil), FXMEP, "", "10")
	check(calc(rows, prices), FXMEP, "500", "")
	check(calc(cash, nil), FXMEP, "", "")
}

func TestBalanceDatesAndReopening(t *testing.T) {
	at := time.Unix(1, 0)
	makeRow := func(day int64, k TxKind, c Currency) TxRecord {
		return TxRecord{ID: 10 - day, AssetID: 1, Kind: k, Currency: c, Quantity: d("1"), Price: d("3"), ExecutedAt: at.Add(time.Duration(day) * time.Hour)}
	}
	rows := []TxRecord{makeRow(4, TxBuy, USD), makeRow(3, TxSell, ARS), makeRow(2, TxSell, USD), makeRow(1, TxBuy, USD), makeRow(0, TxBuy, ARS)}
	prices := []Price{{ID: 2, AssetID: 1, Currency: ARS, Price: d("3"), QuotedAt: at}, {ID: 1, AssetID: 1, Currency: USD, Price: d("0"), QuotedAt: at.Add(time.Hour)}}
	b, err := CalcBalance(nil, rows, prices, nil)
	if err != nil || len(b.Positions) != 1 {
		t.Fatal(b, err)
	}
	h := b.Positions[0]
	if h.CostCurrency != USD || h.AvgCost == nil || !h.AvgCost.Equal(d("3")) || h.Price.ID != 1 {
		t.Fatal(h)
	}
	// Sales survive the sell-to-zero reset.
	if len(h.Sales) != 2 || !h.Sales[0].Remaining.Equal(d("1")) || !h.Sales[1].Remaining.IsZero() {
		t.Fatal(h.Sales)
	}
	if b.Totals[FXMEP].USD == nil || !b.Totals[FXMEP].USD.IsZero() {
		t.Fatal("zero price treated as missing")
	}
}

func TestBalanceWithOpenings(t *testing.T) {
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cost := d("4")
	opening := Opening{PlatformID: 1, AssetID: 1, Quantity: d("10"), AverageCost: &cost, CostCurrency: ARS, AsOf: asOf}
	sell := TxRecord{PlatformID: 1, AssetID: 1, Kind: TxSell, Quantity: d("3"), Price: d("5"), Currency: ARS, ExecutedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)}
	b, err := CalcBalance([]Opening{opening}, []TxRecord{sell}, nil, nil)
	if err != nil || len(b.Positions) != 1 || !b.Positions[0].Quantity.Equal(d("7")) || b.Positions[0].AvgCost == nil || !b.Positions[0].AvgCost.Equal(d("4")) {
		t.Fatal(b, err)
	}

	// An opening without cost is a position with no comparable average cost.
	unknown := Opening{PlatformID: 1, AssetID: 1, Quantity: d("10"), CostCurrency: ARS, AsOf: asOf}
	b, err = CalcBalance([]Opening{unknown}, nil, nil, nil)
	if err != nil || len(b.Positions) != 1 || !b.Positions[0].Quantity.Equal(d("10")) || b.Positions[0].AvgCost != nil {
		t.Fatal(b, err)
	}

	// Selling it all closes the lot, so the next buy sets the cost.
	all := TxRecord{PlatformID: 1, AssetID: 1, Kind: TxSell, Quantity: d("10"), Price: d("5"), Currency: ARS, ExecutedAt: time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)}
	buy := TxRecord{PlatformID: 1, AssetID: 1, Kind: TxBuy, Quantity: d("2"), Price: d("5"), Currency: ARS, ExecutedAt: time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)}
	b, err = CalcBalance([]Opening{unknown}, []TxRecord{buy, all}, nil, nil)
	if err != nil || len(b.Positions) != 1 || !b.Positions[0].Quantity.Equal(d("2")) || b.Positions[0].AvgCost == nil || !b.Positions[0].AvgCost.Equal(d("5")) {
		t.Fatal(b, err)
	}

	// Trades are applied in date order: a sale before the opening has nothing to sell.
	early := TxRecord{PlatformID: 1, AssetID: 1, Kind: TxSell, Quantity: d("3"), Price: d("5"), Currency: ARS, ExecutedAt: time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)}
	if _, err := CalcBalance([]Opening{opening}, []TxRecord{early}, nil, nil); !errors.Is(err, ErrSellExceedsPosition) {
		t.Fatal(err)
	}
}

func TestSellExceedsErrorCarriesQuantities(t *testing.T) {
	check := func(err error, available, requested string) {
		t.Helper()
		var se *SellExceedsError
		if !errors.Is(err, ErrSellExceedsPosition) || !errors.As(err, &se) {
			t.Fatalf("err = %v, want a SellExceedsError", err)
		}
		if !se.Available.Equal(d(available)) || !se.Requested.Equal(d(requested)) {
			t.Fatalf("available %s requested %s, want %s and %s", se.Available, se.Requested, available, requested)
		}
		if msg := "la venta supera la posición: disponible " + available + ", pedido " + requested; se.Error() != msg {
			t.Fatalf("message = %q, want %q", se.Error(), msg)
		}
	}
	sell := func(q string) TxRecord {
		return TxRecord{PlatformID: 1, AssetID: 1, Kind: TxSell, Quantity: d(q), Price: d("1"), Currency: ARS, ExecutedAt: time.Unix(2, 0)}
	}
	buy := TxRecord{PlatformID: 1, AssetID: 1, Kind: TxBuy, Quantity: d("7"), Price: d("1"), Currency: ARS, ExecutedAt: time.Unix(1, 0)}
	_, err := CalcBalance(nil, []TxRecord{buy, sell("10")}, nil, nil)
	check(err, "7", "10")

	// The opening is the first buy lot of the position.
	cost := d("4")
	opening := Opening{PlatformID: 1, AssetID: 1, Quantity: d("5"), AverageCost: &cost, CostCurrency: ARS, AsOf: time.Unix(0, 0)}
	_, err = CalcBalance([]Opening{opening}, []TxRecord{sell("6")}, nil, nil)
	check(err, "5", "6")
}

func TestBalanceSales(t *testing.T) {
	cost := d("4")
	opening := Opening{PlatformID: 1, AssetID: 1, Quantity: d("10"), AverageCost: &cost, CostCurrency: ARS, AsOf: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	trade := func(k TxKind, q string, day int) TxRecord {
		return TxRecord{PlatformID: 1, AssetID: 1, Kind: k, Quantity: d(q), Price: d("5"), Currency: ARS, ExecutedAt: time.Date(2026, 12, day, 15, 0, 0, 0, time.UTC)}
	}
	sale := func(day int, q, remaining string) Sale {
		return Sale{Date: time.Date(2026, 12, day, 15, 0, 0, 0, time.UTC), Quantity: d(q), Remaining: d(remaining)}
	}
	check := func(rows []TxRecord, want ...Sale) {
		t.Helper()
		b, err := CalcBalance([]Opening{opening}, rows, nil, nil)
		if err != nil || len(b.Positions) != 1 {
			t.Fatal(b, err)
		}
		got := b.Positions[0].Sales
		if len(got) != len(want) {
			t.Fatalf("sales = %+v, want %+v", got, want)
		}
		for i := range want {
			if !got[i].Date.Equal(want[i].Date) || !got[i].Quantity.Equal(want[i].Quantity) || !got[i].Remaining.Equal(want[i].Remaining) {
				t.Fatalf("sales = %+v, want %+v", got, want)
			}
		}
	}
	check(nil)
	check([]TxRecord{trade(TxSell, "3", 5)}, sale(5, "3", "7"))
	check([]TxRecord{trade(TxSell, "3", 5), trade(TxBuy, "2", 6), trade(TxSell, "4", 7)}, sale(5, "3", "7"), sale(7, "4", "5"))

	// An opening without cost keeps its sales too.
	unknown := Opening{PlatformID: 1, AssetID: 1, Quantity: d("10"), CostCurrency: ARS, AsOf: opening.AsOf}
	b, err := CalcBalance([]Opening{unknown}, []TxRecord{trade(TxSell, "3", 5)}, nil, nil)
	if err != nil || len(b.Positions) != 1 || len(b.Positions[0].Sales) != 1 || !b.Positions[0].Sales[0].Remaining.Equal(d("7")) {
		t.Fatal(b, err)
	}
}
