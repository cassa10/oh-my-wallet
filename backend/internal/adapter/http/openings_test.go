package http

import (
	"context"
	nethttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// fakeOpenings scopes by userID and counts Apply calls.
type fakeOpenings struct {
	domain.OpeningRepo
	rows    []domain.Opening
	applies int
}

func (f *fakeOpenings) List(_ context.Context, userID int64) ([]domain.Opening, error) {
	var out []domain.Opening
	for _, o := range f.rows {
		if o.UserID == userID {
			out = append(out, o)
		}
	}
	return out, nil
}

func (f *fakeOpenings) Apply(_ context.Context, userID int64, upserts []domain.Opening, _ []domain.Price) error {
	f.applies++
	for _, o := range upserts {
		o.UserID = userID
		f.rows = append(f.rows, o)
	}
	return nil
}

const (
	importHeader = "platform,ticker,asset_type,quantity,currency,average_cost,market_price,quoted_at\n"
	importRow    = "Broker,AAA,stock,10,ARS,4,9,2026-12-01\n"
)

// seedBroker gives user 1 the platform "Broker" (1) and the catalog asset AAA (1).
func seedBroker(s *server) {
	s.platforms.rows[1] = domain.Platform{ID: 1, UserID: 1, Name: "Broker", Kind: domain.PlatformBrokerLocal, BaseCurrency: domain.ARS}
	s.assets.rows[1] = domain.Asset{ID: 1, Ticker: "AAA", Kind: domain.AssetStock, Currency: domain.ARS}
}

func TestOpeningsImport(t *testing.T) {
	s := newServer()
	seedBroker(s)

	rec := s.doCT("POST", "/api/v1/openings/import", importHeader+importRow, "text/csv; charset=utf-8")
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("dry run = %d %s, want 200", rec.Code, rec.Body)
	}
	if body := decodeMap(t, rec); body["applied"] != false || len(body["added"].([]any)) != 1 || s.openings.applies != 0 {
		t.Fatalf("dry run body = %s, applies = %d", rec.Body, s.openings.applies)
	}

	rec = s.doCT("POST", "/api/v1/openings/import?apply=true", importHeader+importRow, "text/csv")
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("apply = %d %s, want 200", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"added":[{"platform_id":1,"asset_id":1,"platform":"Broker","ticker":"AAA"}]`) ||
		decodeMap(t, rec)["applied"] != true || len(s.openings.rows) != 1 || s.openings.rows[0].UserID != 1 {
		t.Fatalf("apply body = %s, rows = %+v", rec.Body, s.openings.rows)
	}

	rec = s.doCT("POST", "/api/v1/openings/import?apply=true", importHeader+importRow, "text/csv")
	if body := decodeMap(t, rec); rec.Code != nethttp.StatusOK || len(body["unchanged"].([]any)) != 1 || len(s.openings.rows) != 1 {
		t.Fatalf("repeat = %d %s, want one unchanged", rec.Code, rec.Body)
	}
}

func TestOpeningsImportBlockedAnswers200WithoutWriting(t *testing.T) {
	s := newServer()
	seedBroker(s)
	rec := s.doCT("POST", "/api/v1/openings/import?apply=true", importHeader+"Broker,CCC,stock,10,ARS,4,9,2026-12-01\n", "text/csv")
	body := decodeMap(t, rec)
	if rec.Code != nethttp.StatusOK || body["applied"] != false || len(body["unknown"].([]any)) != 1 || s.openings.applies != 0 {
		t.Fatalf("code = %d body = %s, applies = %d", rec.Code, rec.Body, s.openings.applies)
	}
}

func TestOpeningsImportErrors(t *testing.T) {
	tests := []struct {
		name, contentType, body, msg string
		want                         int
	}{
		{"json content type", "application/json", importHeader + importRow, "unsupported media type", 415},
		{"no content type", "", importHeader + importRow, "unsupported media type", 415},
		{"wrong header", "text/csv", "platform,ticker\n" + importRow, "encabezado CSV inválido", 400},
		{"zero quantity", "text/csv", importHeader + "Broker,AAA,stock,0,ARS,4,9,2026-12-01\n", "fila 2: cantidad cero", 400},
		{"too large", "text/csv", importHeader + strings.Repeat("A", 1<<20), "body too large", 413},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer()
			seedBroker(s)
			rec := s.doCT("POST", "/api/v1/openings/import?apply=true", tt.body, tt.contentType)
			if rec.Code != tt.want {
				t.Fatalf("code = %d %s, want %d", rec.Code, rec.Body, tt.want)
			}
			if msg := decodeMap(t, rec)["error"]; msg != tt.msg {
				t.Errorf("error = %v, want %q", msg, tt.msg)
			}
			if s.openings.applies != 0 {
				t.Error("an error response wrote openings")
			}
		})
	}
}

// A trade on or before the as_of of its position's opening is a conflict.
func TestTradeOnOpeningDayConflictsOverHTTP(t *testing.T) {
	s := newServer()
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s.openings.rows = []domain.Opening{{UserID: 1, PlatformID: 1, AssetID: 1, Quantity: decimal.NewFromInt(10), CostCurrency: domain.ARS, AsOf: asOf}}
	const buy = `{"platform_id":1,"asset_id":1,"kind":"buy","quantity":"1","price":"1","currency":"ARS","executed_at":"2026-12-01T15:00:00Z"}`
	if rec := s.do("POST", "/api/v1/transactions", buy); rec.Code != nethttp.StatusConflict {
		t.Fatalf("buy on as_of day = %d %s, want 409", rec.Code, rec.Body)
	}
}

// A stored opening missing from the file is reported and kept, on a platform the file covers.
func TestOpeningsImportReportsMissingInFile(t *testing.T) {
	s := newServer()
	seedBroker(s)
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cost := decimal.NewFromInt(4)
	s.openings.rows = []domain.Opening{
		{UserID: 1, PlatformID: 1, AssetID: 1, Quantity: decimal.NewFromInt(10), AverageCost: &cost, CostCurrency: domain.ARS, AsOf: asOf},
		{UserID: 1, PlatformID: 1, AssetID: 2, Quantity: decimal.NewFromInt(5), CostCurrency: domain.ARS, AsOf: asOf},
	}

	rec := s.doCT("POST", "/api/v1/openings/import?apply=true", importHeader+importRow, "text/csv")
	body := decodeMap(t, rec)
	if rec.Code != nethttp.StatusOK || body["applied"] != true || len(body["unchanged"].([]any)) != 1 {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"missing_in_file":[{"platform_id":1,"asset_id":2}]`) {
		t.Fatalf("body = %s, want the stored BBB opening as missing_in_file", rec.Body)
	}
	if len(s.openings.rows) != 2 {
		t.Fatalf("openings = %+v, want the missing one kept", s.openings.rows)
	}
}
