// Package mock is a domain.FXProvider with fixed values for tests and local runs. It makes no network calls.
package mock

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

const name = "mock"

// rates holds one fixed value per kind. Invented test values, not real quotes.
var rates = map[domain.FXKind]domain.FXRate{
	domain.FXOficial: {Buy: decimal.NewFromInt(1000), Sell: decimal.NewFromInt(1050)},
	domain.FXMEP:     {Buy: decimal.NewFromInt(1100), Sell: decimal.NewFromInt(1120)},
	domain.FXCCL:     {Buy: decimal.NewFromInt(1150), Sell: decimal.NewFromInt(1170)},
	domain.FXBlue:    {Buy: decimal.NewFromInt(1180), Sell: decimal.NewFromInt(1200)},
	domain.FXCripto:  {Buy: decimal.NewFromInt(1200), Sell: decimal.NewFromInt(1220)},
}

type Adapter struct{}

var _ domain.FXProvider = (*Adapter)(nil)

func New() *Adapter {
	return &Adapter{}
}

func (*Adapter) Name() string { return name }

// Fetch returns one quote per requested kind that has a fixed value. Other kinds are skipped without error.
func (*Adapter) Fetch(_ context.Context, kinds []domain.FXKind) ([]domain.FXQuote, error) {
	var quotes []domain.FXQuote
	at := time.Now().UTC()
	for _, kind := range kinds {
		rate, ok := rates[kind]
		if !ok {
			continue
		}
		quotes = append(quotes, domain.FXQuote{Kind: kind, FXRate: rate, Source: name, QuotedAt: at})
	}
	return quotes, nil
}
