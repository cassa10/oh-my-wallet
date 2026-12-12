package argentinadatos

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/httpx"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

var wantZone = time.FixedZone("ART", -3*3600)

func newClient() *httpx.Client {
	return httpx.New(httpx.Options{
		MinInterval: -1,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})
}

// recorder wraps h and remembers the request paths it served.
type recorder struct {
	mu    sync.Mutex
	paths []string
	h     http.HandlerFunc
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	r.paths = append(r.paths, req.URL.Path)
	r.mu.Unlock()
	r.h(w, req)
}

func (r *recorder) hits() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.paths...)
}

// captureLog collects the std logger output for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

// bodyServer answers every request with 200 and body.
func bodyServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fixtureServer serves testdata/<last path segment>.json; names maps a casa to another fixture.
// A casa mapped to a name with no file answers 404.
func fixtureServer(t *testing.T, names map[string]string) (*httptest.Server, *recorder) {
	t.Helper()
	rec := &recorder{h: func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		if n, ok := names[name]; ok {
			name = n
		}
		b, err := os.ReadFile("testdata/" + name + ".json")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	return srv, rec
}

func TestFetchLatestOfEachKind(t *testing.T) {
	srv, rec := fixtureServer(t, nil)
	a := New(newClient(), srv.URL)
	kinds := []domain.FXKind{domain.FXOficial, domain.FXBlue, domain.FXMEP, domain.FXCCL, domain.FXCripto}

	got, err := a.Fetch(context.Background(), kinds)
	if err != nil {
		t.Fatal(err)
	}

	want := []struct {
		kind      domain.FXKind
		buy, sell string
		y, m, d   int
		casaPath  string
	}{
		{domain.FXOficial, "1102.12345", "1152.6789", 2030, 3, 3, "oficial"},
		{domain.FXBlue, "1210.1", "1230.3", 2030, 3, 4, "blue"},
		{domain.FXMEP, "1302.55", "1312.65", 2030, 3, 5, "bolsa"},
		{domain.FXCCL, "1403.33", "1413.44", 2030, 3, 6, "contadoconliqui"},
		{domain.FXCripto, "1502.05", "1512.06", 2030, 3, 7, "cripto"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d quotes, want %d: %+v", len(got), len(want), got)
	}
	var paths []string
	for i, w := range want {
		q := got[i]
		if q.Kind != w.kind || q.Source != "argentinadatos" {
			t.Errorf("quote %d: kind/source = %s/%s, want %s/argentinadatos", i, q.Kind, q.Source, w.kind)
		}
		if !q.Buy.Equal(decimal.RequireFromString(w.buy)) || !q.Sell.Equal(decimal.RequireFromString(w.sell)) {
			t.Errorf("%s: buy/sell = %s/%s, want %s/%s", w.kind, q.Buy, q.Sell, w.buy, w.sell)
		}
		wantAt := time.Date(w.y, time.Month(w.m), w.d, 0, 0, 0, 0, wantZone)
		if !q.QuotedAt.Equal(wantAt) {
			t.Errorf("%s: QuotedAt = %s, want %s", w.kind, q.QuotedAt, wantAt)
		}
		if _, off := q.QuotedAt.Zone(); off != -3*3600 {
			t.Errorf("%s: QuotedAt zone offset = %d, want -10800", w.kind, off)
		}
		paths = append(paths, "/v1/cotizaciones/dolares/"+w.casaPath)
	}
	if h := rec.hits(); strings.Join(h, " ") != strings.Join(paths, " ") {
		t.Errorf("requests = %v, want %v", h, paths)
	}
}

func TestName(t *testing.T) {
	if n := New(newClient(), "http://x").Name(); n != "argentinadatos" {
		t.Errorf("Name() = %q", n)
	}
}

// The element of the latest date has a null or missing price: its quote is omitted and logged.
func TestFetchNullPriceInLatestElementIsOmitted(t *testing.T) {
	for _, fx := range []string{"oficial_null", "oficial_venta_null", "oficial_venta_absent"} {
		t.Run(fx, func(t *testing.T) {
			logs := captureLog(t)
			srv, _ := fixtureServer(t, map[string]string{"oficial": fx})
			a := New(newClient(), srv.URL)

			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Kind != domain.FXBlue {
				t.Fatalf("got %+v, want only the blue quote", got)
			}
			if out := logs.String(); !strings.Contains(out, "oficial") || !strings.Contains(out, "skipped") || strings.Contains(out, "http://") {
				t.Errorf("log = %q, want the skip of oficial and no URL", out)
			}
		})
	}
}

func TestFetchOnlyNullQuoteIsNotAnError(t *testing.T) {
	captureLog(t)
	srv, _ := fixtureServer(t, map[string]string{"oficial": "oficial_null"})

	got, err := New(newClient(), srv.URL).Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v; want no quotes and no error", got, err)
	}
}

// The series is not trusted to be sorted: the element of the latest date wins, a tie goes to the later one.
func TestFetchPicksLatestDate(t *testing.T) {
	unsorted, _ := fixtureServer(t, map[string]string{"blue": "blue_unsorted"})
	tie := bodyServer(t, `[{"compra":1,"venta":2,"fecha":"2030-03-01"},{"compra":3,"venta":4,"fecha":"2030-03-01"},{"compra":5,"venta":6,"fecha":"2030-02-28"}]`)
	tests := []struct {
		name      string
		srv       *httptest.Server
		buy, sell string
		day       int
	}{
		{"unsorted", unsorted, "1210.1", "1230.3", 4},
		{"tie", tie, "3", "4", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := New(newClient(), tc.srv.URL).Fetch(context.Background(), []domain.FXKind{domain.FXBlue})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("got %+v, want one quote", got)
			}
			q := got[0]
			if !q.Buy.Equal(decimal.RequireFromString(tc.buy)) || !q.Sell.Equal(decimal.RequireFromString(tc.sell)) {
				t.Errorf("buy/sell = %s/%s, want %s/%s", q.Buy, q.Sell, tc.buy, tc.sell)
			}
			if want := time.Date(2030, 3, tc.day, 0, 0, 0, 0, wantZone); !q.QuotedAt.Equal(want) {
				t.Errorf("QuotedAt = %s, want %s", q.QuotedAt, want)
			}
		})
	}
}

// More significant digits than a float64 holds: the amount must never go through a float.
func TestFetchKeepsExactDecimal(t *testing.T) {
	srv, _ := fixtureServer(t, map[string]string{"blue": "blue_precision"})

	got, err := New(newClient(), srv.URL).Fetch(context.Background(), []domain.FXKind{domain.FXBlue})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Buy.String() != "1234.567890123456789012" || got[0].Sell.String() != "1250.000000000000000001" {
		t.Fatalf("got %+v, want exact 1234.567890123456789012 / 1250.000000000000000001", got)
	}
}

// A kind that fails is logged and skipped; Fetch fails only if no kind produced a quote.
func TestFetchPartialFailureKeepsResolvedQuotes(t *testing.T) {
	logs := captureLog(t)
	srv, _ := fixtureServer(t, map[string]string{"oficial": "missing"}) // 404

	got, err := New(newClient(), srv.URL).Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
	if err != nil {
		t.Fatalf("err = %v, want nil: blue resolved", err)
	}
	if len(got) != 1 || got[0].Kind != domain.FXBlue {
		t.Fatalf("got %+v, want only the blue quote", got)
	}
	if out := logs.String(); !strings.Contains(out, "oficial") || strings.Contains(out, "http://") {
		t.Errorf("log = %q, want the failed kind and no URL", out)
	}
}

func TestFetchFailsWhenNothingResolved(t *testing.T) {
	captureLog(t)
	srv, _ := fixtureServer(t, map[string]string{"oficial": "missing", "blue": "missing"})

	got, err := New(newClient(), srv.URL).Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
	if err == nil || len(got) != 0 {
		t.Fatalf("got %+v, %v; want no quotes and an error", got, err)
	}
	for _, kind := range []string{"oficial", "blue"} {
		if !strings.Contains(err.Error(), kind) {
			t.Errorf("err = %q, want it to name %s", err, kind)
		}
	}
}

func TestFetchCanceledContext(t *testing.T) {
	srv, rec := fixtureServer(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := New(newClient(), srv.URL).Fetch(ctx, []domain.FXKind{domain.FXOficial, domain.FXBlue})
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("got %+v, %v; want nil and context.Canceled", got, err)
	}
	if h := rec.hits(); len(h) != 0 {
		t.Errorf("requests = %v, want none", h)
	}
}

func TestFetchAmountOutOfRange(t *testing.T) {
	for name, body := range map[string]string{
		"huge exponent": `[{"compra":1e2000000000,"venta":2,"fecha":"2030-03-01"}]`,
		"tiny exponent": `[{"compra":1,"venta":1e-2000000000,"fecha":"2030-03-01"}]`,
		"exponent 31":   `[{"compra":1e31,"venta":2,"fecha":"2030-03-01"}]`,
		"exponent -31":  `[{"compra":1,"venta":1e-31,"fecha":"2030-03-01"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			captureLog(t)
			got, err := New(newClient(), bodyServer(t, body).URL).Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
			if err == nil || len(got) != 0 {
				t.Fatalf("got %+v, %v; want no quotes and an error", got, err)
			}
			if !strings.Contains(err.Error(), "oficial") || strings.Contains(err.Error(), "http://") {
				t.Errorf("err = %q, want it to name the kind and hide the URL", err)
			}
		})
	}
}

// A base URL with a query, a fragment or that does not parse could carry a key: reject it without echoing.
func TestFetchInvalidBaseURL(t *testing.T) {
	for name, suffix := range map[string]string{
		"query":      "?apikey=SECRET",
		"fragment":   "#SECRET",
		"unparsable": "/%zzSECRET",
	} {
		t.Run(name, func(t *testing.T) {
			srv, rec := fixtureServer(t, nil)
			logs := captureLog(t)

			got, err := New(newClient(), srv.URL+suffix).Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
			if err == nil || got != nil {
				t.Fatalf("got %+v, %v; want nil and an error", got, err)
			}
			if !strings.Contains(err.Error(), "invalid base URL") {
				t.Errorf("err = %q, want the fixed invalid base URL error", err)
			}
			for _, s := range []string{err.Error(), logs.String()} {
				if strings.Contains(s, "SECRET") {
					t.Errorf("%q leaks the secret", s)
				}
			}
			if h := rec.hits(); len(h) != 0 {
				t.Errorf("requests = %v, want none", h)
			}
		})
	}
}

func TestFetchNoRequestWhenNothingSupported(t *testing.T) {
	for name, kinds := range map[string][]domain.FXKind{
		"unsupported kind": {domain.FXKind("tarjeta")},
		"empty kinds":      {},
		"nil kinds":        nil,
	} {
		t.Run(name, func(t *testing.T) {
			srv, rec := fixtureServer(t, nil)
			got, err := New(newClient(), srv.URL).Fetch(context.Background(), kinds)
			if err != nil || got != nil {
				t.Errorf("got %+v, %v; want nil, nil", got, err)
			}
			if h := rec.hits(); len(h) != 0 {
				t.Errorf("requests = %v, want none", h)
			}
		})
	}
}

// No error may echo the request URL.
func TestFetchErrorsDoNotLeakURL(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		closed bool
	}{
		{"http 500", http.StatusInternalServerError, "boom", false},
		{"broken json", http.StatusOK, `[{"casa": "oficial", `, false},
		{"not an array", http.StatusOK, `{"casa": "oficial"}`, false},
		{"empty array", http.StatusOK, `[]`, false},
		{"bad date", http.StatusOK, `[{"casa":"oficial","compra":1,"venta":2,"fecha":"ayer"}]`, false},
		{"connection refused", 0, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			if c.closed {
				srv.Close()
			}
			captureLog(t)

			got, err := New(newClient(), srv.URL).Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
			if err == nil {
				t.Fatalf("got %+v, want error", got)
			}
			if got != nil {
				t.Errorf("got %+v with error, want nil quotes", got)
			}
			if strings.Contains(err.Error(), "http://") || strings.Contains(err.Error(), "/v1/cotizaciones") {
				t.Errorf("error leaks the URL: %v", err)
			}
		})
	}
}
