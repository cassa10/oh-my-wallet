package http

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// DTOs are the JSON shape of each entity, in snake_case. There is no user_id field
// on purpose: the user never comes from the body. A body id is ignored too (the
// path id wins). Decimals go out as JSON strings and times as RFC3339 in UTC.

type platformDTO struct {
	ID           int64               `json:"id"`
	Name         string              `json:"name"`
	Kind         domain.PlatformKind `json:"kind"`
	Country      string              `json:"country"`
	BaseCurrency domain.Currency     `json:"base_currency"`
	AccountRef   string              `json:"account_ref"`
}

func (d platformDTO) entity(id int64) domain.Platform {
	return domain.Platform{ID: id, Name: d.Name, Kind: d.Kind, Country: d.Country, BaseCurrency: d.BaseCurrency, AccountRef: d.AccountRef}
}

func newPlatformDTO(p domain.Platform) platformDTO {
	return platformDTO{ID: p.ID, Name: p.Name, Kind: p.Kind, Country: p.Country, BaseCurrency: p.BaseCurrency, AccountRef: p.AccountRef}
}

type assetDTO struct {
	ID          int64            `json:"id"`
	Ticker      string           `json:"ticker"`
	Kind        domain.AssetKind `json:"kind"`
	Currency    domain.Currency  `json:"currency"`
	CedearRatio decimal.Decimal  `json:"cedear_ratio"`
	Underlying  string           `json:"underlying"`
}

func (d assetDTO) entity(id int64) domain.Asset {
	return domain.Asset{ID: id, Ticker: d.Ticker, Kind: d.Kind, Currency: d.Currency, CedearRatio: d.CedearRatio, Underlying: d.Underlying}
}

func newAssetDTO(a domain.Asset) assetDTO {
	return assetDTO{ID: a.ID, Ticker: a.Ticker, Kind: a.Kind, Currency: a.Currency, CedearRatio: a.CedearRatio, Underlying: a.Underlying}
}

// fxPointDTO mirrors domain.FXPoint field by field, so the two convert directly.
type fxPointDTO struct {
	Buy    decimal.Decimal `json:"buy"`
	Sell   decimal.Decimal `json:"sell"`
	Source string          `json:"source"`
}

type transactionDTO struct {
	ID         int64                        `json:"id"`
	PlatformID int64                        `json:"platform_id"`
	AssetID    int64                        `json:"asset_id"`
	Kind       domain.TxKind                `json:"kind"`
	Quantity   decimal.Decimal              `json:"quantity"`
	Price      decimal.Decimal              `json:"price"`
	Currency   domain.Currency              `json:"currency"`
	Notes      string                       `json:"notes"`
	ExecutedAt time.Time                    `json:"executed_at"`
	FX         map[domain.FXKind]fxPointDTO `json:"fx"`
}

func (d transactionDTO) entity(id int64) domain.TxRecord {
	fx := make(domain.FXSnapshot, len(d.FX))
	for k, p := range d.FX {
		fx[k] = domain.FXPoint(p)
	}
	return domain.TxRecord{
		ID: id, PlatformID: d.PlatformID, AssetID: d.AssetID, Kind: d.Kind, Quantity: d.Quantity,
		Price: d.Price, Currency: d.Currency, Notes: d.Notes, ExecutedAt: d.ExecutedAt, FX: fx,
	}
}

func newTransactionDTO(r domain.TxRecord) transactionDTO {
	fx := make(map[domain.FXKind]fxPointDTO, len(r.FX))
	for k, p := range r.FX {
		fx[k] = fxPointDTO(p)
	}
	return transactionDTO{
		ID: r.ID, PlatformID: r.PlatformID, AssetID: r.AssetID, Kind: r.Kind, Quantity: r.Quantity,
		Price: r.Price, Currency: r.Currency, Notes: r.Notes, ExecutedAt: r.ExecutedAt.UTC(), FX: fx,
	}
}

type priceDTO struct {
	ID       int64           `json:"id"`
	AssetID  int64           `json:"asset_id"`
	Price    decimal.Decimal `json:"price"`
	Currency domain.Currency `json:"currency"`
	Source   string          `json:"source"` // read only: the use case forces "manual"
	QuotedAt time.Time       `json:"quoted_at"`
}

func (d priceDTO) entity(id int64) domain.Price {
	return domain.Price{ID: id, AssetID: d.AssetID, Price: d.Price, Currency: d.Currency, Source: d.Source, QuotedAt: d.QuotedAt}
}

func newPriceDTO(p domain.Price) priceDTO {
	return priceDTO{ID: p.ID, AssetID: p.AssetID, Price: p.Price, Currency: p.Currency, Source: p.Source, QuotedAt: p.QuotedAt.UTC()}
}
