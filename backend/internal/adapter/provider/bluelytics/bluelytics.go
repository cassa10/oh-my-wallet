// Package bluelytics is the FXProvider for Bluelytics (https://bluelytics.com.ar/api).
// It serves the blue only.
//
// Checked against the public docs and a live GET on 2026-12-12: base URL
// https://api.bluelytics.com.ar, GET /v2/latest, no auth, JSON numbers with two
// decimals, keys oficial and blue with value_buy/value_sell/value_avg, last_update
// in ISO 8601 with -03:00. last_update is documented as the blue's last update.
// Docs publish no usage limit (rate limit: not verified); values refresh every 5
// minutes on weekdays. That the API ever returns null values: not verified,
// handled defensively.
package bluelytics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/httpx"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

const name = "bluelytics"

var _ domain.FXProvider = (*Adapter)(nil)

type Adapter struct {
	client  *httpx.Client
	baseURL string
}

func New(client *httpx.Client, baseURL string) *Adapter {
	return &Adapter{client: client, baseURL: baseURL}
}

func (a *Adapter) Name() string { return name }

// rate holds json.Number, not float64: money must not go through binary floats.
// A JSON null or a missing key leaves it empty.
type rate struct {
	Buy  json.Number `json:"value_buy"`
	Sell json.Number `json:"value_sell"`
}

type latest struct {
	Blue       *rate  `json:"blue"`
	LastUpdate string `json:"last_update"`
}

// Fetch makes one request and returns the blue if it is asked for and has
// values (a null or missing one is logged and skipped). Every other kind is not
// offered by this adapter and makes no request.
func (a *Adapter) Fetch(ctx context.Context, kinds []domain.FXKind) ([]domain.FXQuote, error) {
	base, err := url.Parse(a.baseURL)
	if err != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("bluelytics: invalid base URL") // never echo it: may carry API keys
	}
	if !slices.Contains(kinds, domain.FXBlue) {
		return nil, nil
	}
	body, err := a.client.Get(ctx, base.JoinPath("v2/latest").String())
	if err != nil {
		return nil, fmt.Errorf("bluelytics: %w", err)
	}
	var l latest
	if err := json.Unmarshal(body, &l); err != nil {
		return nil, fmt.Errorf("bluelytics: decode: %w", err)
	}
	at, err := time.Parse(time.RFC3339, l.LastUpdate)
	if err != nil {
		return nil, errors.New("bluelytics: invalid last_update")
	}
	if l.Blue == nil || l.Blue.Buy == "" || l.Blue.Sell == "" {
		log.Printf("%s: %s skipped: null or missing buy/sell", name, domain.FXBlue)
		return nil, nil
	}
	buy, err := parseAmount(l.Blue.Buy)
	if err != nil {
		return nil, fmt.Errorf("bluelytics: %s value_buy: %w", domain.FXBlue, err)
	}
	sell, err := parseAmount(l.Blue.Sell)
	if err != nil {
		return nil, fmt.Errorf("bluelytics: %s value_sell: %w", domain.FXBlue, err)
	}
	return []domain.FXQuote{{Kind: domain.FXBlue, FXRate: domain.FXRate{Buy: buy, Sell: sell}, Source: name, QuotedAt: at}}, nil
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
