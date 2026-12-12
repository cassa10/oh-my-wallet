package bluelytics

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/httpx"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

const lastUpdate = `"last_update":"2026-12-11T19:55:12-03:00"`

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func fixture(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// captureLog collects the std logger output for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

// newAdapter answers every request with status and body.
func newAdapter(t *testing.T, status int, body []byte) (*Adapter, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/v2/latest" {
			t.Errorf("unexpected request path %q", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	client := httpx.New(httpx.Options{MinInterval: -1, Sleep: func(context.Context, time.Duration) error { return nil }})
	return New(client, srv.URL), &hits
}

func TestName(t *testing.T) {
	if got := New(nil, "").Name(); got != "bluelytics" {
		t.Errorf("Name() = %q", got)
	}
}

func TestFetchBlue(t *testing.T) {
	a, hits := newAdapter(t, http.StatusOK, fixture(t, "latest.json"))
	got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXBlue})
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Errorf("requests = %d, want 1", hits.Load())
	}
	at := time.Date(2026, 12, 11, 19, 55, 12, 0, time.FixedZone("", -3*3600))
	want := domain.FXQuote{Kind: domain.FXBlue, FXRate: domain.FXRate{Buy: dec("1317.40"), Sell: dec("1359.95")}, Source: "bluelytics", QuotedAt: at}
	if len(got) != 1 {
		t.Fatalf("got %d quotes, want 1: %+v", len(got), got)
	}
	g := got[0]
	if g.Kind != want.Kind || !g.Buy.Equal(want.Buy) || !g.Sell.Equal(want.Sell) || g.Source != want.Source || !g.QuotedAt.Equal(want.QuotedAt) {
		t.Errorf("quote = %+v, want %+v", g, want)
	}
	if _, off := g.QuotedAt.Zone(); off != -3*3600 {
		t.Errorf("zone offset = %ds, want -10800s", off)
	}
}

func TestFetchSupportedKindsOnly(t *testing.T) {
	tests := []struct {
		name  string
		kinds []domain.FXKind
		want  []domain.FXKind
		hits  int32
	}{
		{"blue", []domain.FXKind{domain.FXBlue}, []domain.FXKind{domain.FXBlue}, 1},
		{"oficial and blue", []domain.FXKind{domain.FXOficial, domain.FXBlue}, []domain.FXKind{domain.FXBlue}, 1},
		{"unsupported mixed with blue", []domain.FXKind{domain.FXBlue, domain.FXMEP}, []domain.FXKind{domain.FXBlue}, 1},
		{"only oficial", []domain.FXKind{domain.FXOficial}, nil, 0},
		{"only mep", []domain.FXKind{domain.FXMEP}, nil, 0},
		{"mep ccl cripto oficial", []domain.FXKind{domain.FXMEP, domain.FXCCL, domain.FXCripto, domain.FXOficial}, nil, 0},
		{"no kinds", nil, nil, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, hits := newAdapter(t, http.StatusOK, fixture(t, "latest.json"))
			got, err := a.Fetch(context.Background(), tc.kinds)
			if err != nil {
				t.Fatal(err)
			}
			if tc.hits == 0 && got != nil {
				t.Errorf("got %+v, want nil", got)
			}
			var kinds []domain.FXKind
			for _, q := range got {
				kinds = append(kinds, q.Kind)
			}
			if !slices.Equal(kinds, tc.want) {
				t.Errorf("kinds = %v, want %v", kinds, tc.want)
			}
			if hits.Load() != tc.hits {
				t.Errorf("requests = %d, want %d", hits.Load(), tc.hits)
			}
		})
	}
}

// A null or missing value is not an error and must not become a quote with a zero rate.
func TestFetchOmitsNullValues(t *testing.T) {
	oficial := `"oficial":{"value_buy":1201.35,"value_sell":1243.80}`
	tests := []struct {
		name string
		body []byte
	}{
		{"null buy", fixture(t, "latest_null_buy.json")},
		{"null sell", []byte(`{` + oficial + `,"blue":{"value_buy":1317.40,"value_sell":null},` + lastUpdate + `}`)},
		{"absent buy", []byte(`{` + oficial + `,"blue":{"value_sell":1359.95},` + lastUpdate + `}`)},
		{"null blue", []byte(`{` + oficial + `,"blue":null,` + lastUpdate + `}`)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLog(t)
			a, _ := newAdapter(t, http.StatusOK, tc.body)
			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXBlue})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 0 {
				t.Errorf("got %+v, want no quotes", got)
			}
			if out := logs.String(); !strings.Contains(out, "skipped") || strings.Contains(out, "http://") {
				t.Errorf("log = %q, want the skip and no URL", out)
			}
		})
	}
}

func TestFetchErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"http 500", http.StatusInternalServerError, "boom"},
		{"broken json", http.StatusOK, `{"blue":{"value_buy":`},
		{"bad last_update", http.StatusOK, `{"blue":{"value_buy":1,"value_sell":2},"last_update":"ayer"}`},
		{"missing last_update", http.StatusOK, `{"blue":{"value_buy":1,"value_sell":2}}`},
		{"huge exponent", http.StatusOK, `{"blue":{"value_buy":1e2000000000,"value_sell":2},` + lastUpdate + `}`},
		{"exponent 31", http.StatusOK, `{"blue":{"value_buy":1e31,"value_sell":2},` + lastUpdate + `}`},
		{"exponent -31", http.StatusOK, `{"blue":{"value_buy":1,"value_sell":1e-31},` + lastUpdate + `}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newAdapter(t, tc.status, []byte(tc.body))
			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXOficial, domain.FXBlue})
			if err == nil {
				t.Fatalf("got %+v, want error", got)
			}
			if got != nil {
				t.Errorf("got %+v with error, want nil", got)
			}
			if strings.Contains(err.Error(), "SECRET") {
				t.Errorf("error leaks the API key: %v", err)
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
			a, hits := newAdapter(t, http.StatusOK, fixture(t, "latest.json"))
			a.baseURL += suffix
			got, err := a.Fetch(context.Background(), []domain.FXKind{domain.FXBlue})
			if err == nil || got != nil {
				t.Fatalf("got %+v, %v; want nil and an error", got, err)
			}
			if !strings.Contains(err.Error(), "invalid base URL") || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("err = %q, want the fixed invalid base URL error without the secret", err)
			}
			if hits.Load() != 0 {
				t.Errorf("requests = %d, want none", hits.Load())
			}
		})
	}
}
