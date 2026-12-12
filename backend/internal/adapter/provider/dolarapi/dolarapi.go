// Package dolarapi is a domain.FXProvider for https://dolarapi.com (public, no key).
// Endpoints and casa names checked against https://dolarapi.com/openapi.json
// and live responses. Its data-use page (/docs/uso.html) asks to cite DolarApi
// in anything published from the data and suggests one query per series every 3 hours.
package dolarapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/httpx"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

const name = "dolarapi"

// casas maps each supported kind to its /v1/dolares/{casa} path segment.
// bolsa is documented as "Dólar MEP".
var casas = map[domain.FXKind]string{
	domain.FXOficial: "oficial",
	domain.FXBlue:    "blue",
	domain.FXMEP:     "bolsa",
	domain.FXCCL:     "contadoconliqui",
	domain.FXCripto:  "cripto",
}

type Adapter struct {
	client  *httpx.Client
	baseURL string // e.g. https://dolarapi.com, no trailing slash
}

var _ domain.FXProvider = (*Adapter)(nil)

func New(client *httpx.Client, baseURL string) *Adapter {
	return &Adapter{client: client, baseURL: baseURL}
}

func (*Adapter) Name() string { return name }

// Fetch makes one request per supported kind and ignores the others without a
// request. Kinds that fail (request error or invalid payload) do not discard
// the ones already resolved: they are logged and skipped, because the usecase
// drops every quote when Fetch returns an error. Fetch returns an error only
// when at least one kind failed and none produced a quote (all errors joined,
// each naming its kind). A quote with a null buy or sell is logged and skipped,
// not an error; a buy or sell key that is absent is an invalid payload.
// A canceled context aborts at once with its error. A base URL with a query,
// a fragment or that does not parse is refused: it may carry an API key.
func (a *Adapter) Fetch(ctx context.Context, kinds []domain.FXKind) ([]domain.FXQuote, error) {
	if u, err := url.Parse(a.baseURL); err != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New(name + ": invalid base URL") // never echo it
	}
	var quotes []domain.FXQuote
	var errs []error
	for _, kind := range kinds {
		casa, ok := casas[kind]
		if !ok {
			continue
		}
		q, err := a.fetchOne(ctx, kind, casa)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			err = fmt.Errorf("%s: %w", kind, err) // httpx errors carry no URL: do not add it
			log.Printf("%s: %v", name, err)
			errs = append(errs, err)
			continue
		}
		if q != nil {
			quotes = append(quotes, *q)
		}
	}
	if len(quotes) == 0 && len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return quotes, nil
}

// response holds only the fields used. Amounts stay raw JSON so they reach
// decimal without a float64; an absent key leaves them empty, a null is the literal null.
type response struct {
	Compra             json.RawMessage `json:"compra"`
	Venta              json.RawMessage `json:"venta"`
	FechaActualizacion time.Time       `json:"fechaActualizacion"`
}

// fetchOne returns nil, nil when the source has no buy or sell price.
func (a *Adapter) fetchOne(ctx context.Context, kind domain.FXKind, casa string) (*domain.FXQuote, error) {
	body, err := a.client.Get(ctx, a.baseURL+"/v1/dolares/"+casa)
	if err != nil {
		return nil, err
	}
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, err
	}
	if r.FechaActualizacion.IsZero() {
		return nil, errors.New("missing fechaActualizacion")
	}
	if len(r.Compra) == 0 || len(r.Venta) == 0 {
		return nil, errors.New("missing compra or venta")
	}
	if string(r.Compra) == "null" || string(r.Venta) == "null" {
		log.Printf("%s: %s skipped: null buy or sell", name, kind)
		return nil, nil
	}
	buy, err := parseAmount(r.Compra)
	if err != nil {
		return nil, err
	}
	sell, err := parseAmount(r.Venta)
	if err != nil {
		return nil, err
	}
	return &domain.FXQuote{
		Kind:     kind,
		FXRate:   domain.FXRate{Buy: buy, Sell: sell},
		Source:   name,
		QuotedAt: r.FechaActualizacion,
	}, nil
}

// parseAmount rejects exponents outside [-30, 30]: no real quote needs them.
func parseAmount(raw json.RawMessage) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(string(raw))
	if err != nil {
		return decimal.Decimal{}, err
	}
	if e := d.Exponent(); e < -30 || e > 30 {
		return decimal.Decimal{}, errors.New("amount out of range")
	}
	return d, nil
}
