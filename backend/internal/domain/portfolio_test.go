package domain

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// decimal.NewFromString refuses exponents over MaxDecodeExponent (10000), so build
// the 1e2000000000 and 1e-2000000000 of a hostile caller by hand.
var (
	bigExp  = decimal.New(1, 2000000000)
	tinyExp = decimal.New(1, -2000000000)
)

func fxp(buy, sell, src string) FXPoint { return FXPoint{Buy: d(buy), Sell: d(sell), Source: src} }

func validPlatform() Platform {
	return Platform{ID: 1, UserID: 1, Name: "IBKR", Kind: PlatformBrokerIntl, Country: "US", BaseCurrency: USD, AccountRef: "U123"}
}

func validAsset() Asset {
	return Asset{ID: 1, Ticker: "AAPL", Kind: AssetStock, Currency: USD}
}

func validTxRecord() TxRecord {
	return TxRecord{
		ID: 1, UserID: 1, PlatformID: 1, AssetID: 1, Kind: TxBuy,
		Quantity: d("10"), Price: d("100"), Currency: USD,
		ExecutedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func validPrice() Price {
	return Price{ID: 1, UserID: 1, AssetID: 1, Price: d("100"), Currency: USD, Source: "manual", QuotedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

// checkValidate asserts err is nil, or ErrInvalid mentioning field.
func checkValidate(t *testing.T, err error, field string) {
	t.Helper()
	if field == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if !strings.Contains(err.Error(), field) {
		t.Fatalf("err = %q, want it to mention %q", err, field)
	}
}

func TestPlatformValidate(t *testing.T) {
	tests := []struct {
		name  string
		mut   func(*Platform)
		field string
	}{
		{"valid", func(*Platform) {}, ""},
		{"empty account ref is optional", func(p *Platform) { p.AccountRef = "" }, ""},
		{"wallet kind", func(p *Platform) { p.Kind = PlatformWallet }, ""},
		{"unknown kind", func(p *Platform) { p.Kind = "casino" }, "kind"},
		{"empty kind", func(p *Platform) { p.Kind = "" }, "kind"},
		{"currency EUR", func(p *Platform) { p.BaseCurrency = "EUR" }, "base_currency"},
		{"empty name", func(p *Platform) { p.Name = "" }, "name"},
		{"blank name", func(p *Platform) { p.Name = "  " }, "name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validPlatform()
			tt.mut(&p)
			checkValidate(t, p.Validate(), tt.field)
		})
	}
}

func TestAssetValidate(t *testing.T) {
	tests := []struct {
		name  string
		mut   func(*Asset)
		field string
	}{
		{"valid stock", func(*Asset) {}, ""},
		{"valid cedear", func(a *Asset) { a.Kind = AssetCedear; a.CedearRatio = d("10"); a.Underlying = "AAPL" }, ""},
		{"ratio not required outside cedear", func(a *Asset) { a.Kind = AssetBond }, ""},
		{"empty ticker", func(a *Asset) { a.Ticker = "" }, "ticker"},
		{"blank ticker", func(a *Asset) { a.Ticker = "  " }, "ticker"},
		{"unknown kind", func(a *Asset) { a.Kind = "nft" }, "kind"},
		{"currency EUR", func(a *Asset) { a.Currency = "EUR" }, "currency"},
		{"cedear without ratio", func(a *Asset) { a.Kind = AssetCedear }, "cedear_ratio"},
		{"cedear negative ratio", func(a *Asset) { a.Kind = AssetCedear; a.CedearRatio = d("-1") }, "cedear_ratio"},
		{"cedear ratio huge exponent", func(a *Asset) { a.Kind = AssetCedear; a.CedearRatio = bigExp }, "cedear_ratio exponent"},
		{"ratio huge exponent outside cedear", func(a *Asset) { a.CedearRatio = bigExp }, "cedear_ratio exponent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := validAsset()
			tt.mut(&a)
			checkValidate(t, a.Validate(), tt.field)
		})
	}
}

func TestAssetNormalize(t *testing.T) {
	// Only the ratio may change; the rest of the asset must come back as it went in.
	check := func(a Asset, wantRatio string) {
		t.Helper()
		got := a.Normalize()
		if !got.CedearRatio.Equal(d(wantRatio)) {
			t.Errorf("%s: ratio = %s, want %s", a.Kind, got.CedearRatio, wantRatio)
		}
		got.CedearRatio, a.CedearRatio = decimal.Zero, decimal.Zero
		if got.ID != a.ID || got.Ticker != a.Ticker || got.Kind != a.Kind || got.Currency != a.Currency || got.Underlying != a.Underlying {
			t.Errorf("%s: Normalize() = %+v, want the other fields of %+v", a.Kind, got, a)
		}
	}
	for _, kind := range []AssetKind{AssetStock, AssetBond, AssetCrypto, AssetFund, AssetCash} {
		check(Asset{ID: 3, Ticker: "X", Kind: kind, Currency: USD, CedearRatio: d("5"), Underlying: "U"}, "0")
	}
	check(Asset{ID: 3, Ticker: "X", Kind: AssetCedear, Currency: ARS, CedearRatio: d("10"), Underlying: "U"}, "10")
}

func TestTxRecordValidate(t *testing.T) {
	tests := []struct {
		name  string
		mut   func(*TxRecord)
		field string
	}{
		{"valid", func(*TxRecord) {}, ""},
		{"valid with full snapshot", func(r *TxRecord) {
			r.FX = FXSnapshot{FXOficial: fxp("1000", "1010", "a"), FXMEP: fxp("1100", "1110", "b"), FXCCL: fxp("1200", "1210", "c"), FXCripto: fxp("1300", "1310", "d")}
		}, ""},
		{"zero price", func(r *TxRecord) { r.Price = d("0") }, ""},
		{"non-position kind", func(r *TxRecord) { r.Kind = TxDividend }, ""},
		{"unknown kind", func(r *TxRecord) { r.Kind = "swap" }, "kind"},
		{"currency EUR", func(r *TxRecord) { r.Currency = "EUR" }, "currency"},
		{"zero quantity", func(r *TxRecord) { r.Quantity = d("0") }, "quantity"},
		{"negative quantity", func(r *TxRecord) { r.Quantity = d("-1") }, "quantity"},
		{"negative price", func(r *TxRecord) { r.Price = d("-1") }, "price"},
		{"zero executed_at", func(r *TxRecord) { r.ExecutedAt = time.Time{} }, "executed_at"},
		{"fx empty source", func(r *TxRecord) { r.FX = FXSnapshot{FXMEP: fxp("1100", "1110", "")} }, "source"},
		{"fx buy zero", func(r *TxRecord) { r.FX = FXSnapshot{FXMEP: fxp("0", "1110", "b")} }, "fx"},
		{"fx sell negative", func(r *TxRecord) { r.FX = FXSnapshot{FXCCL: fxp("1200", "-1", "c")} }, "fx"},
		{"fx blue not allowed", func(r *TxRecord) { r.FX = FXSnapshot{FXBlue: fxp("1", "1", "x")} }, "fx"},
		{"quantity huge exponent", func(r *TxRecord) { r.Quantity = bigExp }, "quantity exponent"},
		{"price huge exponent", func(r *TxRecord) { r.Price = bigExp }, "price exponent"},
		{"fx buy huge exponent", func(r *TxRecord) { r.FX = FXSnapshot{FXMEP: FXPoint{Buy: bigExp, Sell: d("1110"), Source: "b"}} }, "fx mep buy exponent"},
		{"fx sell huge exponent", func(r *TxRecord) { r.FX = FXSnapshot{FXMEP: FXPoint{Buy: d("1100"), Sell: bigExp, Source: "b"}} }, "fx mep sell exponent"},
		{"tiny exponent", func(r *TxRecord) { r.Quantity = tinyExp }, "quantity exponent"},
		{"exponent 30 is the limit", func(r *TxRecord) { r.Quantity = d("1e30") }, ""},
		{"exponent 31 is over", func(r *TxRecord) { r.Quantity = d("1e31") }, "quantity exponent"},
		{"exponent -30 is the limit", func(r *TxRecord) { r.Quantity = d("1e-30") }, ""},
		{"exponent -31 is over", func(r *TxRecord) { r.Quantity = d("1e-31") }, "quantity exponent"},
		{"zero with exponent 31 is over", func(r *TxRecord) { r.Price = d("0e31") }, "price exponent"},
		{"zero with exponent -31 is over", func(r *TxRecord) { r.Price = d("0e-31") }, "price exponent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := validTxRecord()
			tt.mut(&r)
			checkValidate(t, r.Validate(), tt.field)
		})
	}
}

func TestPriceValidate(t *testing.T) {
	tests := []struct {
		name  string
		mut   func(*Price)
		field string
	}{
		{"valid", func(*Price) {}, ""},
		{"zero price", func(p *Price) { p.Price = d("0") }, ""},
		{"negative price", func(p *Price) { p.Price = d("-1") }, "price"},
		{"currency EUR", func(p *Price) { p.Currency = "EUR" }, "currency"},
		{"empty source", func(p *Price) { p.Source = "" }, "source"},
		{"zero quoted_at", func(p *Price) { p.QuotedAt = time.Time{} }, "quoted_at"},
		{"price huge exponent", func(p *Price) { p.Price = bigExp }, "price exponent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validPrice()
			tt.mut(&p)
			checkValidate(t, p.Validate(), tt.field)
		})
	}
}

func TestResolveFX(t *testing.T) {
	quotes := map[FXKind]FXQuote{
		FXOficial: {Kind: FXOficial, FXRate: FXRate{Buy: d("1000"), Sell: d("1010")}, Source: "lookup-oficial"},
		FXMEP:     {Kind: FXMEP, FXRate: FXRate{Buy: d("1100"), Sell: d("1110")}, Source: "lookup-mep"},
		FXCCL:     {Kind: FXCCL, FXRate: FXRate{Buy: d("1200"), Sell: d("1210")}, Source: "lookup-ccl"},
	}
	lookup := func(k FXKind) (FXQuote, error) {
		if q, ok := quotes[k]; ok {
			return q, nil
		}
		return FXQuote{}, fmt.Errorf("at %s: %w", k, ErrNotFound)
	}
	none := func(FXKind) (FXQuote, error) { return FXQuote{}, ErrNotFound }

	tests := []struct {
		name     string
		explicit FXSnapshot
		lookup   func(FXKind) (FXQuote, error)
		want     FXSnapshot
	}{
		{
			"explicit wins over lookup",
			FXSnapshot{FXMEP: fxp("1", "2", "manual")},
			func(k FXKind) (FXQuote, error) {
				if k == FXMEP {
					return quotes[FXMEP], nil
				}
				return FXQuote{}, ErrNotFound
			},
			FXSnapshot{FXMEP: fxp("1", "2", "manual")},
		},
		{"missing stays absent", nil, none, FXSnapshot{}},
		{"lookup fills only kinds with a quote", nil, lookup, FXSnapshot{
			FXOficial: fxp("1000", "1010", "lookup-oficial"),
			FXMEP:     fxp("1100", "1110", "lookup-mep"),
			FXCCL:     fxp("1200", "1210", "lookup-ccl"),
		}},
		{"mix: explicit oficial, lookup mep+ccl, cripto absent", FXSnapshot{FXOficial: fxp("5", "6", "manual")}, lookup, FXSnapshot{
			FXOficial: fxp("5", "6", "manual"),
			FXMEP:     fxp("1100", "1110", "lookup-mep"),
			FXCCL:     fxp("1200", "1210", "lookup-ccl"),
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveFX(tt.explicit, tt.lookup)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got == nil {
				t.Fatal("got nil snapshot, want non-nil")
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d kinds %v, want %d", len(got), got, len(tt.want))
			}
			for k, w := range tt.want {
				g, ok := got[k]
				if !ok || !g.Buy.Equal(w.Buy) || !g.Sell.Equal(w.Sell) || g.Source != w.Source {
					t.Errorf("%s = %+v (present %v), want %+v", k, g, ok, w)
				}
			}
		})
	}
}

func TestResolveFXLookupError(t *testing.T) {
	boom := errors.New("db down")
	lookup := func(k FXKind) (FXQuote, error) {
		if k == FXMEP {
			return FXQuote{}, fmt.Errorf("at mep: %w", boom)
		}
		return FXQuote{}, ErrNotFound
	}
	got, err := ResolveFX(FXSnapshot{FXOficial: fxp("1", "2", "manual")}, lookup)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want it to wrap the lookup error", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, must not look like ErrNotFound", err)
	}
	if got == nil {
		t.Fatal("got nil snapshot on error, want non-nil")
	}
}
