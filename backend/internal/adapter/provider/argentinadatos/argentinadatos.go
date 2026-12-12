// Package argentinadatos is a domain.FXProvider backed by the public
// ArgentinaDatos API (base URL https://api.argentinadatos.com).
package argentinadatos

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

const source = "argentinadatos"

// art is a fixed zone: time.LoadLocation needs tzdata, which slim images may lack.
var art = time.FixedZone("ART", -3*3600)

// Casas of GET {base}/v1/cotizaciones/dolares/{casa}. Verified against
// https://argentinadatos.com/docs/operations/get-cotizaciones-dolares-casa.md
// (endpoint and the casas oficial, blue, bolsa, contadoconliqui, cripto) and
// with a live GET of each. Not documented: the order of the series (observed
// ascending by fecha on all five), so the latest element is picked by fecha, not by position.
var casas = map[domain.FXKind]string{
	domain.FXOficial: "oficial",
	domain.FXBlue:    "blue",
	domain.FXMEP:     "bolsa",
	domain.FXCCL:     "contadoconliqui",
	domain.FXCripto:  "cripto",
}

type Adapter struct {
	client  *httpx.Client
	baseURL string
}

var _ domain.FXProvider = (*Adapter)(nil)

func New(client *httpx.Client, baseURL string) *Adapter {
	return &Adapter{client: client, baseURL: baseURL}
}

func (a *Adapter) Name() string { return source }

// item is one element of the series. A JSON null or a missing key leaves a json.Number empty.
type item struct {
	Compra json.Number `json:"compra"`
	Venta  json.Number `json:"venta"`
	Fecha  string      `json:"fecha"`
}

// Fetch asks one request per supported kind (the whole history, ~500 KB) and
// keeps the element with the latest fecha of each series (a tie goes to the later
// one). If it has a null or missing compra or venta its quote is logged and
// omitted: no fallback to an older element, which would pass a stale rate off as
// current. A kind that fails (request error or invalid payload) is logged and
// skipped, not discarding the ones already resolved: the usecase drops every
// quote when Fetch returns an error. Fetch returns an error only when at least
// one kind failed and none produced a quote (all errors joined, each naming its
// kind). A canceled context aborts at once with its error. A base URL with a
// query, a fragment or that does not parse is refused: it may carry an API key.
func (a *Adapter) Fetch(ctx context.Context, kinds []domain.FXKind) ([]domain.FXQuote, error) {
	if u, err := url.Parse(a.baseURL); err != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New(source + ": invalid base URL") // never echo it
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
			err = fmt.Errorf("%s %s: %w", source, kind, err) // httpx errors carry no URL: do not add it
			log.Print(err)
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

// fetchOne returns nil, nil when the latest element has no buy or sell price.
func (a *Adapter) fetchOne(ctx context.Context, kind domain.FXKind, casa string) (*domain.FXQuote, error) {
	body, err := a.client.Get(ctx, a.baseURL+"/v1/cotizaciones/dolares/"+casa)
	if err != nil {
		return nil, err
	}
	var series []item
	if err := json.Unmarshal(body, &series); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if len(series) == 0 {
		return nil, errors.New("empty series")
	}
	// One pass; any bad fecha fails the kind: skipping it could pick a stale element as the latest.
	latest, latestAt := 0, time.Time{}
	for i, it := range series {
		at, err := time.ParseInLocation("2006-01-02", it.Fecha, art)
		if err != nil {
			return nil, errors.New("invalid fecha")
		}
		if i == 0 || !at.Before(latestAt) {
			latest, latestAt = i, at
		}
	}
	last := series[latest]
	if last.Compra == "" || last.Venta == "" {
		log.Printf("%s: %s skipped: null or missing buy/sell", source, kind)
		return nil, nil
	}
	buy, err := parseAmount(last.Compra)
	if err != nil {
		return nil, fmt.Errorf("compra: %w", err)
	}
	sell, err := parseAmount(last.Venta)
	if err != nil {
		return nil, fmt.Errorf("venta: %w", err)
	}
	return &domain.FXQuote{
		Kind:     kind,
		FXRate:   domain.FXRate{Buy: buy, Sell: sell},
		Source:   source,
		QuotedAt: latestAt,
	}, nil
}

// parseAmount rejects exponents outside [-30, 30]: no real quote needs them.
func parseAmount(n json.Number) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(n.String())
	if err != nil {
		return decimal.Decimal{}, err
	}
	if e := d.Exponent(); e < -30 || e > 30 {
		return decimal.Decimal{}, errors.New("amount out of range")
	}
	return d, nil
}
