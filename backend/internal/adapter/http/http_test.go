package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
	"github.com/cassa10/oh-my-wallet/backend/internal/usecase"
)

// The fakes embed the port, so a method a test does not need panics if called.

type fakePlatforms struct {
	domain.PlatformRepo
	rows map[int64]domain.Platform
	err  error // fails every call
}

func (f *fakePlatforms) Create(_ context.Context, p domain.Platform) (domain.Platform, error) {
	if f.err != nil {
		return domain.Platform{}, f.err
	}
	p.ID = int64(len(f.rows) + 1)
	f.rows[p.ID] = p
	return p, nil
}

func (f *fakePlatforms) Get(_ context.Context, userID, id int64) (domain.Platform, error) {
	p, ok := f.rows[id]
	switch {
	case f.err != nil:
		return domain.Platform{}, f.err
	case !ok || p.UserID != userID:
		return domain.Platform{}, domain.ErrNotFound
	}
	return p, nil
}

func (f *fakePlatforms) List(_ context.Context, userID int64) ([]domain.Platform, error) {
	var out []domain.Platform
	for _, p := range f.rows {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	return out, f.err
}

func (f *fakePlatforms) Update(_ context.Context, p domain.Platform) error {
	if _, err := f.Get(context.Background(), p.UserID, p.ID); err != nil {
		return err
	}
	f.rows[p.ID] = p
	return nil
}

func (f *fakePlatforms) Delete(_ context.Context, userID, id int64) error {
	if _, err := f.Get(context.Background(), userID, id); err != nil {
		return err
	}
	delete(f.rows, id)
	return nil
}

type fakeAssets struct {
	domain.AssetRepo
	rows map[int64]domain.Asset
}

func (f *fakeAssets) Create(_ context.Context, a domain.Asset) (domain.Asset, error) {
	a.ID = 7
	f.rows[a.ID] = a
	return a, nil
}

func (f *fakeAssets) Get(_ context.Context, id int64) (domain.Asset, error) {
	a, ok := f.rows[id]
	if !ok {
		return domain.Asset{}, domain.ErrNotFound
	}
	return a, nil
}

func (f *fakeAssets) List(context.Context) ([]domain.Asset, error) {
	var out []domain.Asset
	for _, a := range f.rows {
		out = append(out, a)
	}
	return out, nil
}

func (f *fakeAssets) Update(ctx context.Context, a domain.Asset) error {
	if _, err := f.Get(ctx, a.ID); err != nil {
		return err
	}
	f.rows[a.ID] = a
	return nil
}

func (f *fakeAssets) Delete(ctx context.Context, id int64) error {
	if _, err := f.Get(ctx, id); err != nil {
		return err
	}
	delete(f.rows, id)
	return nil
}

type fakeTxs struct {
	domain.TransactionRepo
	rows      map[int64]domain.TxRecord
	createErr error // fails Create only
}

func (f *fakeTxs) Create(_ context.Context, r domain.TxRecord) (domain.TxRecord, error) {
	if f.createErr != nil {
		return domain.TxRecord{}, f.createErr
	}
	r.ID = int64(len(f.rows) + 1)
	f.rows[r.ID] = r
	return r, nil
}

func (f *fakeTxs) Get(_ context.Context, userID, id int64) (domain.TxRecord, error) {
	r, ok := f.rows[id]
	if !ok || r.UserID != userID {
		return domain.TxRecord{}, domain.ErrNotFound
	}
	return r, nil
}

func (f *fakeTxs) Update(_ context.Context, r domain.TxRecord) error {
	f.rows[r.ID] = r
	return nil
}

func (f *fakeTxs) Delete(ctx context.Context, userID, id int64) error {
	if _, err := f.Get(ctx, userID, id); err != nil {
		return err
	}
	delete(f.rows, id)
	return nil
}

type fakePrices struct {
	domain.PriceRepo
	rows map[int64]domain.Price
}

func (f *fakePrices) Create(_ context.Context, p domain.Price) (domain.Price, error) {
	p.ID = 9
	f.rows[p.ID] = p
	return p, nil
}

func (f *fakePrices) Get(_ context.Context, userID, id int64) (domain.Price, error) {
	p, ok := f.rows[id]
	if !ok || p.UserID != userID {
		return domain.Price{}, domain.ErrNotFound
	}
	return p, nil
}

func (f *fakePrices) List(_ context.Context, userID, _ int64) ([]domain.Price, error) {
	var out []domain.Price
	for _, p := range f.rows {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakePrices) Update(ctx context.Context, p domain.Price) error {
	if _, err := f.Get(ctx, p.UserID, p.ID); err != nil {
		return err
	}
	f.rows[p.ID] = p
	return nil
}

func (f *fakePrices) Delete(ctx context.Context, userID, id int64) error {
	if _, err := f.Get(ctx, userID, id); err != nil {
		return err
	}
	delete(f.rows, id)
	return nil
}

// fakeFX has a DB quote for oficial only.
type fakeFX struct{ domain.FXRateRepo }

func (fakeFX) At(_ context.Context, kind domain.FXKind, _ time.Time, _ time.Duration) (domain.FXQuote, error) {
	if kind != domain.FXOficial {
		return domain.FXQuote{}, domain.ErrNotFound
	}
	return domain.FXQuote{
		Kind:   kind,
		FXRate: domain.FXRate{Buy: decimal.NewFromInt(1000), Sell: decimal.RequireFromString("1050.5")},
		Source: "mock",
	}, nil
}

type server struct {
	router    chi.Router
	platforms *fakePlatforms
	assets    *fakeAssets
	txs       *fakeTxs
	openings  *fakeOpenings
}

func newServer() *server {
	s := &server{
		platforms: &fakePlatforms{rows: map[int64]domain.Platform{}},
		assets:    &fakeAssets{rows: map[int64]domain.Asset{}},
		txs:       &fakeTxs{rows: map[int64]domain.TxRecord{}},
		openings:  &fakeOpenings{},
	}
	s.router = chi.NewRouter()
	Mount(s.router, &usecase.Portfolio{
		Platforms: s.platforms, Transactions: s.txs, FX: fakeFX{},
		Assets: s.assets, Prices: &fakePrices{rows: map[int64]domain.Price{}}, Openings: s.openings,
	})
	return s
}

// do sends the body as application/json.
func (s *server) do(method, path, body string) *httptest.ResponseRecorder {
	return s.doCT(method, path, body, "application/json")
}

// doCT is do with an explicit Content-Type; "" sends none.
func (s *server) doCT(method, path, body, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	return rec
}

func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q is not a JSON object: %v", rec.Body.String(), err)
	}
	return m
}

const platformBody = `{"name":"IOL","kind":"broker_local","country":"AR","base_currency":"ARS","account_ref":"123"}`

func TestPlatformCRUD(t *testing.T) {
	s := newServer()

	rec := s.do("POST", "/api/v1/platforms", `{"user_id":99,"id":55,"name":"IOL","kind":"broker_local","base_currency":"ARS"}`)
	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("POST = %d %s, want 201", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type = %q", ct)
	}
	got := decodeMap(t, rec)
	if got["id"] != float64(1) || got["name"] != "IOL" || got["base_currency"] != "ARS" {
		t.Errorf("body = %v", got)
	}
	if _, ok := got["user_id"]; ok {
		t.Error("response exposes user_id")
	}
	if p := s.platforms.rows[1]; p.UserID != DefaultUserID || p.ID != 1 {
		t.Errorf("stored = %+v, want user %d and id 1 (body user_id and id ignored)", p, DefaultUserID)
	}

	if rec := s.do("GET", "/api/v1/platforms", ""); rec.Code != nethttp.StatusOK || !strings.HasPrefix(rec.Body.String(), `[{"id":1,`) {
		t.Errorf("list = %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("GET", "/api/v1/platforms/1", ""); rec.Code != nethttp.StatusOK {
		t.Errorf("GET /1 = %d", rec.Code)
	}

	rec = s.do("PUT", "/api/v1/platforms/1", `{"user_id":99,"name":"IOL 2","kind":"broker_local","base_currency":"ARS"}`)
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("PUT = %d %s, want 200", rec.Code, rec.Body)
	}
	if got := decodeMap(t, rec); got["name"] != "IOL 2" || got["id"] != float64(1) {
		t.Errorf("PUT body = %v", got)
	}
	if p := s.platforms.rows[1]; p.Name != "IOL 2" || p.UserID != DefaultUserID {
		t.Errorf("stored after PUT = %+v", p)
	}

	if rec := s.do("DELETE", "/api/v1/platforms/1", ""); rec.Code != nethttp.StatusNoContent || rec.Body.Len() != 0 {
		t.Errorf("DELETE = %d %q, want 204 and no body", rec.Code, rec.Body)
	}
	if rec := s.do("GET", "/api/v1/platforms/1", ""); rec.Code != nethttp.StatusNotFound {
		t.Errorf("GET after delete = %d, want 404", rec.Code)
	}
}

func TestErrorStatuses(t *testing.T) {
	// Mute the log of the 500 cases.
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	secret := errors.New("pq: password authentication failed for user omw")
	tests := []struct {
		name    string
		repoErr error
		method  string
		path    string
		body    string
		want    int
	}{
		{"malformed json", nil, "POST", "/api/v1/platforms", `{`, 400},
		{"empty body", nil, "POST", "/api/v1/platforms", ``, 400},
		{"field of wrong type", nil, "POST", "/api/v1/platforms", `{"name":5}`, 400},
		{"domain invalid", nil, "POST", "/api/v1/platforms", `{"name":"x","kind":"nope","base_currency":"ARS"}`, 400},
		{"trailing garbage", nil, "POST", "/api/v1/platforms", platformBody + `xyz`, 400},
		{"invalid id GET", nil, "GET", "/api/v1/platforms/abc", ``, 400},
		{"invalid id PUT", nil, "PUT", "/api/v1/platforms/abc", platformBody, 400},
		{"invalid id DELETE", nil, "DELETE", "/api/v1/platforms/abc", ``, 400},
		{"unparseable decimal", nil, "POST", "/api/v1/transactions", `{"quantity":"abc"}`, 400},
		{"unparseable executed_at", nil, "POST", "/api/v1/transactions", `{"executed_at":"yesterday"}`, 400},
		{"not found", nil, "GET", "/api/v1/platforms/42", ``, 404},
		{"not found PUT", nil, "PUT", "/api/v1/platforms/42", platformBody, 404},
		{"conflict", domain.ErrConflict, "DELETE", "/api/v1/platforms/1", ``, 409},
		{"repo says invalid", domain.ErrInvalid, "POST", "/api/v1/platforms", platformBody, 400},
		{"unexpected error", secret, "GET", "/api/v1/platforms", ``, 500},
		{"unexpected error on create", secret, "POST", "/api/v1/platforms", platformBody, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer()
			s.platforms.rows[1] = domain.Platform{ID: 1, UserID: DefaultUserID, Name: "x", Kind: domain.PlatformBank, BaseCurrency: domain.ARS}
			s.platforms.err = tt.repoErr

			rec := s.do(tt.method, tt.path, tt.body)
			if rec.Code != tt.want {
				t.Fatalf("code = %d %s, want %d", rec.Code, rec.Body, tt.want)
			}
			if msg, _ := decodeMap(t, rec)["error"].(string); msg == "" {
				t.Errorf("body %q has no error message", rec.Body)
			}
			if strings.Contains(rec.Body.String(), "password") {
				t.Errorf("body leaks the internal error: %s", rec.Body)
			}
		})
	}
}

func TestTransactionJSON(t *testing.T) {
	s := newServer()
	body := `{"user_id":99,"platform_id":1,"asset_id":2,"kind":"buy","quantity":"10.5","price":"0.1",` +
		`"currency":"USD","notes":"n","executed_at":"2026-05-01T12:00:00-03:00",` +
		`"fx":{"mep":{"buy":"1100","sell":"1120.25","source":"me"}}}`

	rec := s.do("POST", "/api/v1/transactions", body)
	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("POST = %d %s, want 201", rec.Code, rec.Body)
	}
	got := decodeMap(t, rec)
	if got["quantity"] != "10.5" || got["price"] != "0.1" {
		t.Errorf("decimals = %v / %v, want JSON strings", got["quantity"], got["price"])
	}
	if got["executed_at"] != "2026-05-01T15:00:00Z" {
		t.Errorf("executed_at = %v, want RFC3339 in UTC", got["executed_at"])
	}
	fx, _ := got["fx"].(map[string]any)
	mep, _ := fx["mep"].(map[string]any)
	oficial, _ := fx["oficial"].(map[string]any)
	if mep["sell"] != "1120.25" || mep["source"] != "me" || oficial["sell"] != "1050.5" || oficial["source"] != "mock" || len(fx) != 2 {
		t.Errorf("fx = %v, want the explicit mep and the DB oficial", fx)
	}
	if _, ok := got["user_id"]; ok {
		t.Error("response exposes user_id")
	}
	if r := s.txs.rows[1]; r.UserID != DefaultUserID {
		t.Errorf("stored user = %d, want %d", r.UserID, DefaultUserID)
	}

	// PUT with no fx keeps the stored snapshot.
	put := `{"platform_id":1,"asset_id":2,"kind":"buy","quantity":"20","price":"0.1","currency":"USD","executed_at":"2026-05-01T12:00:00-03:00"}`
	rec = s.do("PUT", "/api/v1/transactions/1", put)
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("PUT = %d %s, want 200", rec.Code, rec.Body)
	}
	if got := decodeMap(t, rec); got["quantity"] != "20" || len(got["fx"].(map[string]any)) != 2 {
		t.Errorf("PUT body = %v", got)
	}
}

func TestAssetAndPriceCreate(t *testing.T) {
	s := newServer()

	rec := s.do("POST", "/api/v1/assets", `{"ticker":"GGAL","kind":"cedear","currency":"ARS","cedear_ratio":"10","underlying":"GGAL"}`)
	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("POST asset = %d %s, want 201", rec.Code, rec.Body)
	}
	if got := decodeMap(t, rec); got["id"] != float64(7) || got["cedear_ratio"] != "10" {
		t.Errorf("asset = %v", got)
	}

	rec = s.do("POST", "/api/v1/prices", `{"asset_id":7,"price":"12.5","currency":"USD","source":"hacker","quoted_at":"2026-05-01T00:00:00Z"}`)
	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("POST price = %d %s, want 201", rec.Code, rec.Body)
	}
	if got := decodeMap(t, rec); got["source"] != "manual" || got["price"] != "12.5" {
		t.Errorf("price = %v, want source manual", got)
	}
}

type step struct {
	method, path, body string
	want               int
	has                string // substring of the response body; "" skips the check
}

// walk runs the steps in order against one server and reports each mismatch.
func walk(t *testing.T, s *server, steps []step) {
	t.Helper()
	for _, st := range steps {
		rec := s.do(st.method, st.path, st.body)
		if rec.Code != st.want {
			t.Errorf("%s %s = %d %s, want %d", st.method, st.path, rec.Code, rec.Body, st.want)
		} else if st.has != "" && !strings.Contains(rec.Body.String(), st.has) {
			t.Errorf("%s %s body = %s, want it to contain %s", st.method, st.path, rec.Body, st.has)
		}
	}
}

func TestAssetRoutes(t *testing.T) {
	const a = `{"ticker":"GGAL","kind":"cedear","currency":"ARS","cedear_ratio":"10","underlying":"GGAL"}`
	walk(t, newServer(), []step{
		{"POST", "/api/v1/assets", a, 201, `"id":7`},
		{"GET", "/api/v1/assets", ``, 200, `"ticker":"GGAL"`},
		{"GET", "/api/v1/assets/7", ``, 200, `"ticker":"GGAL"`},
		{"GET", "/api/v1/assets/8", ``, 404, ""},
		{"PUT", "/api/v1/assets/7", `{"ticker":"YPF","kind":"stock","currency":"ARS"}`, 200, `"ticker":"YPF"`},
		{"GET", "/api/v1/assets/7", ``, 200, `"ticker":"YPF"`},
		{"PUT", "/api/v1/assets/8", a, 404, ""},
		{"DELETE", "/api/v1/assets/8", ``, 404, ""},
		{"DELETE", "/api/v1/assets/7", ``, 204, ""},
		{"GET", "/api/v1/assets/7", ``, 404, ""},
		{"GET", "/api/v1/assets", ``, 200, `[]`},
	})
}

func TestPriceRoutes(t *testing.T) {
	const p = `{"asset_id":7,"price":"12.5","currency":"USD","quoted_at":"2026-05-01T00:00:00Z"}`
	walk(t, newServer(), []step{
		{"POST", "/api/v1/prices", p, 201, `"id":9`},
		{"GET", "/api/v1/prices", ``, 200, `"price":"12.5"`},
		{"GET", "/api/v1/prices/9", ``, 200, `"price":"12.5"`},
		{"GET", "/api/v1/prices/10", ``, 404, ""},
		{"PUT", "/api/v1/prices/9", `{"asset_id":7,"price":"13","currency":"USD","quoted_at":"2026-05-01T00:00:00Z"}`, 200, `"price":"13"`},
		{"GET", "/api/v1/prices/9", ``, 200, `"price":"13"`},
		{"PUT", "/api/v1/prices/10", p, 404, ""},
		{"DELETE", "/api/v1/prices/10", ``, 404, ""},
		{"DELETE", "/api/v1/prices/9", ``, 204, ""},
		{"GET", "/api/v1/prices/9", ``, 404, ""},
		{"GET", "/api/v1/prices", ``, 200, `[]`},
	})
}

// curl and editors end the body with a newline: that is not trailing data.
func TestBodyTrailingWhitespaceIsOK(t *testing.T) {
	if rec := newServer().do("POST", "/api/v1/platforms", platformBody+"\n "); rec.Code != nethttp.StatusCreated {
		t.Fatalf("code = %d %s, want 201", rec.Code, rec.Body)
	}
}

func TestContentTypeMustBeJSON(t *testing.T) {
	tests := []struct {
		name, method, path, contentType string
		want                            int
	}{
		{"POST without content-type", "POST", "/api/v1/platforms", "", 415},
		{"POST text/plain", "POST", "/api/v1/platforms", "text/plain", 415},
		{"PUT without content-type", "PUT", "/api/v1/platforms/1", "", 415},
		{"POST json with charset", "POST", "/api/v1/platforms", "application/json; charset=utf-8", 201},
		{"POST json in other case", "POST", "/api/v1/platforms", "Application/JSON", 201},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer()
			rec := s.doCT(tt.method, tt.path, platformBody, tt.contentType)
			if rec.Code != tt.want {
				t.Fatalf("code = %d %s, want %d", rec.Code, rec.Body, tt.want)
			}
			if tt.want == 415 {
				if msg := decodeMap(t, rec)["error"]; msg != "unsupported media type" {
					t.Errorf("error = %v, want %q", msg, "unsupported media type")
				}
				if len(s.platforms.rows) != 0 {
					t.Error("the body was used despite the content-type")
				}
			}
		})
	}
}

func TestBodyTooLarge(t *testing.T) {
	s := newServer()
	rec := s.do("POST", "/api/v1/platforms", `{"name":"`+strings.Repeat("a", 70<<10)+`"}`) // over maxBody (64 KiB)
	if rec.Code != nethttp.StatusRequestEntityTooLarge {
		t.Fatalf("code = %d, want 413", rec.Code)
	}
	if msg := decodeMap(t, rec)["error"]; msg != "body too large" {
		t.Errorf("error = %v, want %q", msg, "body too large")
	}
}

// The decode error text of encoding/json names Go types and fields: it must not reach the client.
func TestInvalidBodyMessageIsFixed(t *testing.T) {
	tests := []struct{ name, path, body string }{
		{"broken json", "/api/v1/platforms", `{`},
		{"empty body", "/api/v1/platforms", ``},
		{"field of wrong type", "/api/v1/platforms", `{"name":5}`},
		{"trailing garbage", "/api/v1/platforms", platformBody + `xyz`},
		{"second json value", "/api/v1/platforms", platformBody + platformBody},
		{"unparseable decimal", "/api/v1/transactions", `{"quantity":"abc"}`},
		{"unparseable executed_at", "/api/v1/transactions", `{"executed_at":"yesterday"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newServer().do("POST", tt.path, tt.body)
			if rec.Code != nethttp.StatusBadRequest {
				t.Fatalf("code = %d %s, want 400", rec.Code, rec.Body)
			}
			if msg := decodeMap(t, rec)["error"]; msg != "invalid body" {
				t.Errorf("error = %v, want exactly %q", msg, "invalid body")
			}
		})
	}
}

// A create that hits ErrNotFound means a foreign key (platform, asset) that does not exist.
func TestCreateReferencedIDNotFound(t *testing.T) {
	s := newServer()
	s.txs.createErr = domain.ErrNotFound
	body := `{"platform_id":999,"asset_id":2,"kind":"buy","quantity":"1","price":"1","currency":"USD","executed_at":"2026-05-01T12:00:00Z"}`

	rec := s.do("POST", "/api/v1/transactions", body)
	if rec.Code != nethttp.StatusUnprocessableEntity {
		t.Fatalf("code = %d %s, want 422", rec.Code, rec.Body)
	}
	if msg := decodeMap(t, rec)["error"]; msg != "referenced id not found" {
		t.Errorf("error = %v, want %q", msg, "referenced id not found")
	}
}

const (
	buy7   = `{"platform_id":1,"asset_id":1,"kind":"buy","quantity":"7","price":"1","currency":"USD","executed_at":"2026-05-01T12:00:00Z"}`
	sell5  = `{"platform_id":1,"asset_id":1,"kind":"sell","quantity":"5","price":"1","currency":"USD","executed_at":"2026-05-02T12:00:00Z"}`
	sell10 = `{"platform_id":1,"asset_id":1,"kind":"sell","quantity":"10","price":"1","currency":"USD","executed_at":"2026-05-02T12:00:00Z"}`
)

// A sell beyond its position is a 409 that says what was held and what was asked.
func TestPositionErrorsAreConflicts(t *testing.T) {
	walk(t, newServer(), []step{
		{"POST", "/api/v1/transactions", buy7, 201, ""},
		{"POST", "/api/v1/transactions", sell10, 409, `"error":"la venta supera la posición: disponible 7, pedido 10"`},
		{"POST", "/api/v1/transactions", sell5, 201, ""},
		{"PUT", "/api/v1/transactions/2", sell10, 409, `"error":"la venta supera la posición: disponible 7, pedido 10"`},
		{"DELETE", "/api/v1/transactions/1", ``, 409, `"error":"la venta supera la posición: disponible 0, pedido 5"`},
		{"DELETE", "/api/v1/transactions/2", ``, 204, ""},
		{"DELETE", "/api/v1/transactions/1", ``, 204, ""},
	})
}

// JSON numbers without quotes must not go through float64.
func TestDecimalNumberKeepsAllDigits(t *testing.T) {
	const exact = "123456789012345678.123456789" // 27 significant digits; a float64 keeps 15 to 17
	s := newServer()
	body := `{"platform_id":1,"asset_id":2,"kind":"buy","quantity":1,"price":` + exact +
		`,"currency":"USD","executed_at":"2026-05-01T12:00:00Z"}`

	rec := s.do("POST", "/api/v1/transactions", body)
	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("POST = %d %s, want 201", rec.Code, rec.Body)
	}
	if got := s.txs.rows[1].Price; !got.Equal(decimal.RequireFromString(exact)) {
		t.Errorf("stored price = %s, want %s", got, exact)
	}
	if got := decodeMap(t, rec)["price"]; got != exact {
		t.Errorf("returned price = %v, want %q", got, exact)
	}
}
