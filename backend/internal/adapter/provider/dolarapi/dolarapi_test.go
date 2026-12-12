package dolarapi

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/httpx"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// secretPrefix stands in for a credential carried in the base URL: no error or log may echo it.
const secretPrefix = "/SECRET"

// routes maps a casa to its handler; any other casa answers 404.
type routes map[string]http.HandlerFunc

func fixture(t *testing.T, name string) http.HandlerFunc {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return body(string(b))
}

func body(s string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(s)) }
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

// newAdapter serves rs and returns an adapter on it plus the request paths seen so far.
func newAdapter(t *testing.T, rs routes) (*Adapter, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	mux := http.NewServeMux()
	for casa, h := range rs {
		mux.HandleFunc(secretPrefix+"/v1/dolares/"+casa, h)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return New(newClient(), srv.URL+secretPrefix), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(paths)
	}
}

func newClient() *httpx.Client {
	return httpx.New(httpx.Options{
		MinInterval: -1,
		MaxAttempts: 1,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})
}

func allFixtures(t *testing.T) routes {
	return routes{
		"oficial":         fixture(t, "oficial.json"),
		"blue":            fixture(t, "blue.json"),
		"bolsa":           fixture(t, "bolsa.json"),
		"contadoconliqui": fixture(t, "contadoconliqui.json"),
		"cripto":          fixture(t, "cripto.json"),
	}
}

// captureLog collects the std logger output for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestName(t *testing.T) {
	a, _ := newAdapter(t, nil)
	if got := a.Name(); got != "dolarapi" {
		t.Fatalf("Name() = %q", got)
	}
}

func TestFetchAllKinds(t *testing.T) {
	a, paths := newAdapter(t, allFixtures(t))
	kinds := []domain.FXKind{domain.FXOficial, domain.FXBlue, domain.FXMEP, domain.FXCCL, domain.FXCripto}

	got, err := a.Fetch(context.Background(), kinds)
	if err != nil {
		t.Fatal(err)
	}

	want := []domain.FXQuote{
		{Kind: domain.FXOficial, FXRate: domain.FXRate{Buy: dec("1000.5"), Sell: dec("1020")}, QuotedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
		{Kind: domain.FXBlue, FXRate: domain.FXRate{Buy: dec("1100.25"), Sell: dec("1120.75")}, QuotedAt: time.Date(2026, 1, 2, 4, 5, 6, 0, time.UTC)},
		{Kind: domain.FXMEP, FXRate: domain.FXRate{Buy: dec("1050.1"), Sell: dec("1060.9")}, QuotedAt: time.Date(2026, 1, 2, 5, 6, 7, 0, time.UTC)},
		{Kind: domain.FXCCL, FXRate: domain.FXRate{Buy: dec("1070.33"), Sell: dec("1080.44")}, QuotedAt: time.Date(2026, 1, 2, 6, 7, 8, 0, time.UTC)},
		// more digits than a float64 holds: proves the amount never goes through a float
		{Kind: domain.FXCripto, FXRate: domain.FXRate{Buy: dec("1090.123456789012345678"), Sell: dec("1099.99")}, QuotedAt: time.Date(2026, 1, 2, 7, 8, 9, 0, time.UTC)},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d quotes, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Kind != w.Kind || !g.Buy.Equal(w.Buy) || !g.Sell.Equal(w.Sell) || !g.QuotedAt.Equal(w.QuotedAt) || g.Source != "dolarapi" {
			t.Errorf("quote %d = %+v, want %+v with Source dolarapi", i, g, w)
		}
	}
	wantPaths := []string{"oficial", "blue", "bolsa", "contadoconliqui", "cripto"}
	for i := range wantPaths {
		wantPaths[i] = secretPrefix + "/v1/dolares/" + wantPaths[i]
	}
	if !slices.Equal(paths(), wantPaths) {
		t.Errorf("requests = %v, want %v", paths(), wantPaths)
	}
}

func TestFetchNullQuoteOmitted(t *testing.T) {
	for name, oficial := range map[string]http.HandlerFunc{
		"compra null": fixture(t, "oficial_compra_null.json"),
		"venta null":  body(`{"compra":1000.5,"venta":null,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLog(t)
			a, _ := newAdapter(t, routes{"oficial": oficial, "blue": fixture(t, "blue.json")})

			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Kind != domain.FXBlue {
				t.Fatalf("got %+v, want only the blue quote", got)
			}
			if out := logs.String(); !strings.Contains(out, "oficial") || !strings.Contains(out, "skipped") || strings.Contains(out, "SECRET") {
				t.Errorf("log = %q, want the skip of oficial and no URL secret", out)
			}
		})
	}
}

// A key that is absent is a malformed payload, not a null price.
func TestFetchMissingKeyIsAnError(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"compra absent": body(`{"venta":1020,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
		"venta absent":  body(`{"compra":1000.5,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := newAdapter(t, routes{"oficial": h})
			captureLog(t)

			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
			if err == nil || len(got) != 0 {
				t.Fatalf("got %+v, %v; want no quotes and an error", got, err)
			}
			if !strings.Contains(err.Error(), "oficial") {
				t.Errorf("err = %q, want it to name the kind", err)
			}
		})
	}
}

func TestFetchOnlyNullQuoteIsNotAnError(t *testing.T) {
	a, _ := newAdapter(t, routes{"oficial": fixture(t, "oficial_compra_null.json")})

	got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v; want no quotes and no error", got, err)
	}
}

func TestFetchPartialFailureKeepsResolvedQuotes(t *testing.T) {
	logs := captureLog(t)
	a, _ := newAdapter(t, routes{"oficial": status(500), "blue": fixture(t, "blue.json")})

	got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
	if err != nil {
		t.Fatalf("err = %v, want nil: blue resolved", err)
	}
	if len(got) != 1 || got[0].Kind != domain.FXBlue {
		t.Fatalf("got %+v, want only the blue quote", got)
	}
	out := logs.String()
	if !strings.Contains(out, "oficial") || strings.Contains(out, "SECRET") {
		t.Errorf("log = %q, want the failed kind and no URL secret", out)
	}
}

func TestFetchFailsWhenNothingResolved(t *testing.T) {
	a, _ := newAdapter(t, routes{"oficial": status(500), "blue": body("{")})
	captureLog(t)

	got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
	if err == nil || len(got) != 0 {
		t.Fatalf("got %+v, %v; want no quotes and an error", got, err)
	}
	for _, kind := range []string{"oficial", "blue"} {
		if !strings.Contains(err.Error(), kind) {
			t.Errorf("err = %q, want it to name %s", err, kind)
		}
	}
}

func TestFetchInvalidPayload(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"broken json":   body("{"),
		"missing date":  body(`{"compra":1000.5,"venta":1020}`),
		"bad date":      body(`{"compra":1000.5,"venta":1020,"fechaActualizacion":"ayer"}`),
		"not a number":  body(`{"compra":"abc","venta":1020,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
		"huge exponent": body(`{"compra":1e2000000000,"venta":1020,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
		"tiny exponent": body(`{"compra":1000.5,"venta":1e-2000000000,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
		"exponent 31":   body(`{"compra":1e31,"venta":1020,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
		"exponent -31":  body(`{"compra":1000.5,"venta":1e-31,"fechaActualizacion":"2026-01-02T03:04:05.000Z"}`),
		"empty object":  body(`{}`),
		"array payload": body(`[]`),
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := newAdapter(t, routes{"oficial": h})
			captureLog(t)

			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
			if err == nil || len(got) != 0 {
				t.Fatalf("got %+v, %v; want no quotes and an error", got, err)
			}
			if !strings.Contains(err.Error(), "oficial") {
				t.Errorf("err = %q, want it to name the kind", err)
			}
		})
	}
}

func TestFetchErrorHidesURL(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{"http 500": status(500), "broken json": body("{")} {
		t.Run(name, func(t *testing.T) {
			a, _ := newAdapter(t, routes{"oficial": h})
			logs := captureLog(t)

			_, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
			if err == nil {
				t.Fatal("want an error")
			}
			for _, s := range []string{err.Error(), logs.String()} {
				if strings.Contains(s, "SECRET") || strings.Contains(s, "/v1/dolares") || strings.Contains(s, "http://") {
					t.Errorf("%q leaks the URL", s)
				}
			}
		})
	}

	// httpx unwraps the *url.Error of a network failure, which would carry the URL.
	t.Run("connection refused", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		base := srv.URL + secretPrefix
		srv.Close()
		logs := captureLog(t)

		_, err := New(newClient(), base).Fetch(context.Background(), []domain.FXKind{domain.FXOficial})
		if err == nil {
			t.Fatal("want an error")
		}
		for _, s := range []string{err.Error(), logs.String()} {
			if strings.Contains(s, "SECRET") || strings.Contains(s, "/v1/dolares") || strings.Contains(s, "http://") {
				t.Errorf("%q leaks the URL", s)
			}
		}
	})
}

// A base URL with a query, a fragment or that does not parse could carry a key: reject it without echoing.
func TestFetchInvalidBaseURL(t *testing.T) {
	for name, suffix := range map[string]string{
		"query":      "?apikey=SECRET",
		"fragment":   "#SECRET",
		"unparsable": "/%zzSECRET",
	} {
		t.Run(name, func(t *testing.T) {
			a, paths := newAdapter(t, allFixtures(t))
			a.baseURL += suffix
			logs := captureLog(t)

			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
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
			if p := paths(); len(p) != 0 {
				t.Errorf("requests = %v, want none", p)
			}
		})
	}
}

func TestFetchSkipsUnsupportedKinds(t *testing.T) {
	a, paths := newAdapter(t, allFixtures(t))

	got, err := a.Fetch(context.Background(), []domain.FXKind{"euro"})
	if err != nil || got != nil {
		t.Fatalf("got %+v, %v; want nil, nil", got, err)
	}
	if p := paths(); len(p) != 0 {
		t.Fatalf("unsupported kind sent requests: %v", p)
	}

	got, err = a.Fetch(context.Background(), []domain.FXKind{"euro", domain.FXBlue})
	if err != nil || len(got) != 1 || got[0].Kind != domain.FXBlue {
		t.Fatalf("got %+v, %v; want only the blue quote", got, err)
	}
	if p := paths(); len(p) != 1 {
		t.Fatalf("requests = %v, want only blue's", p)
	}
}

func TestFetchNoKinds(t *testing.T) {
	a, paths := newAdapter(t, allFixtures(t))
	for _, kinds := range [][]domain.FXKind{nil, {}} {
		got, err := a.Fetch(context.Background(), kinds)
		if err != nil || got != nil {
			t.Fatalf("Fetch(%v) = %+v, %v; want nil, nil", kinds, got, err)
		}
	}
	if p := paths(); len(p) != 0 {
		t.Fatalf("requests = %v, want none", p)
	}
}

func TestFetchCanceledContext(t *testing.T) {
	a, paths := newAdapter(t, allFixtures(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := a.Fetch(ctx, []domain.FXKind{domain.FXOficial, domain.FXBlue})
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("got %+v, %v; want nil and context.Canceled", got, err)
	}
	if p := paths(); len(p) != 0 {
		t.Fatalf("requests = %v, want none", p)
	}
}
