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
		b, e := CalcBalance(rows, p, fx)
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
	if _, err := CalcBalance(rows[:1], nil, fx); !errors.Is(err, ErrSellExceedsPosition) {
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
	b, err := CalcBalance(rows, prices, nil)
	if err != nil || len(b.Positions) != 1 {
		t.Fatal(b, err)
	}
	h := b.Positions[0]
	if h.CostCurrency != USD || h.AvgCost == nil || !h.AvgCost.Equal(d("3")) || h.Price.ID != 1 {
		t.Fatal(h)
	}
	if b.Totals[FXMEP].USD == nil || !b.Totals[FXMEP].USD.IsZero() {
		t.Fatal("zero price treated as missing")
	}
}
