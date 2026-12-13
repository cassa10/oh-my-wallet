package usecase

import (
	"context"
	"maps"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// PriceSourceManual is the Source of every price entered by hand.
const PriceSourceManual = "manual"

// Portfolio holds the CRUD use cases of platforms, assets, transactions and prices.
// Every user-data method scopes by userID and overwrites the entity's UserID with
// it, so an id sent by a client never wins. Repo errors (ErrNotFound, ErrConflict,
// ErrInvalid) are returned as is; check them with errors.Is.
type Portfolio struct {
	Platforms    domain.PlatformRepo
	Assets       domain.AssetRepo
	Transactions domain.TransactionRepo
	Prices       domain.PriceRepo
	FX           domain.FXRateRepo
}

func (s *Portfolio) CreatePlatform(ctx context.Context, userID int64, p domain.Platform) (domain.Platform, error) {
	p.UserID = userID
	if err := p.Validate(); err != nil {
		return domain.Platform{}, err
	}
	return s.Platforms.Create(ctx, p)
}

func (s *Portfolio) GetPlatform(ctx context.Context, userID, id int64) (domain.Platform, error) {
	return s.Platforms.Get(ctx, userID, id)
}

func (s *Portfolio) ListPlatforms(ctx context.Context, userID int64) ([]domain.Platform, error) {
	return s.Platforms.List(ctx, userID)
}

// UpdatePlatform returns the platform as stored.
func (s *Portfolio) UpdatePlatform(ctx context.Context, userID int64, p domain.Platform) (domain.Platform, error) {
	p.UserID = userID
	if err := p.Validate(); err != nil {
		return domain.Platform{}, err
	}
	if err := s.Platforms.Update(ctx, p); err != nil {
		return domain.Platform{}, err
	}
	return p, nil
}

func (s *Portfolio) DeletePlatform(ctx context.Context, userID, id int64) error {
	return s.Platforms.Delete(ctx, userID, id)
}

// Assets are a global catalog: no userID.

func (s *Portfolio) CreateAsset(ctx context.Context, a domain.Asset) (domain.Asset, error) {
	if err := a.Validate(); err != nil {
		return domain.Asset{}, err
	}
	return s.Assets.Create(ctx, a.Normalize())
}

func (s *Portfolio) GetAsset(ctx context.Context, id int64) (domain.Asset, error) {
	return s.Assets.Get(ctx, id)
}

func (s *Portfolio) ListAssets(ctx context.Context) ([]domain.Asset, error) {
	return s.Assets.List(ctx)
}

// UpdateAsset returns the asset as stored: only a cedear keeps its ratio.
func (s *Portfolio) UpdateAsset(ctx context.Context, a domain.Asset) (domain.Asset, error) {
	if err := a.Validate(); err != nil {
		return domain.Asset{}, err
	}
	a = a.Normalize()
	if err := s.Assets.Update(ctx, a); err != nil {
		return domain.Asset{}, err
	}
	return a, nil
}

func (s *Portfolio) DeleteAsset(ctx context.Context, id int64) error {
	return s.Assets.Delete(ctx, id)
}

// CreateTransaction freezes the FX snapshot: an explicit point of the input wins,
// the other kinds come from the FX quote at executed_at (max age DefaultFXMaxAge),
// and a kind with no quote stays absent.
func (s *Portfolio) CreateTransaction(ctx context.Context, userID int64, r domain.TxRecord) (domain.TxRecord, error) {
	r.UserID = userID
	if err := r.Validate(); err != nil {
		return domain.TxRecord{}, err
	}
	fx, err := domain.ResolveFX(r.FX, func(k domain.FXKind) (domain.FXQuote, error) {
		return s.FX.At(ctx, k, r.ExecutedAt, domain.DefaultFXMaxAge)
	})
	if err != nil {
		return domain.TxRecord{}, err
	}
	r.FX = fx
	return s.Transactions.Create(ctx, r)
}

func (s *Portfolio) GetTransaction(ctx context.Context, userID, id int64) (domain.TxRecord, error) {
	return s.Transactions.Get(ctx, userID, id)
}

func (s *Portfolio) ListTransactions(ctx context.Context, userID int64, f domain.TxFilter) ([]domain.TxRecord, error) {
	return s.Transactions.List(ctx, userID, f)
}

// UpdateTransaction never looks up FX again: the snapshot is historical. It keeps
// the stored points and overlays the explicit ones of the input, per kind.
// It returns the record as stored.
func (s *Portfolio) UpdateTransaction(ctx context.Context, userID int64, r domain.TxRecord) (domain.TxRecord, error) {
	r.UserID = userID
	if err := r.Validate(); err != nil {
		return domain.TxRecord{}, err
	}
	cur, err := s.Transactions.Get(ctx, userID, r.ID)
	if err != nil {
		return domain.TxRecord{}, err
	}
	fx := domain.FXSnapshot{}
	maps.Copy(fx, cur.FX)
	maps.Copy(fx, r.FX)
	r.FX = fx
	if err := s.Transactions.Update(ctx, r); err != nil {
		return domain.TxRecord{}, err
	}
	return r, nil
}

func (s *Portfolio) DeleteTransaction(ctx context.Context, userID, id int64) error {
	return s.Transactions.Delete(ctx, userID, id)
}

// CreatePrice forces Source to PriceSourceManual, whatever the input says.
func (s *Portfolio) CreatePrice(ctx context.Context, userID int64, p domain.Price) (domain.Price, error) {
	p.UserID = userID
	p.Source = PriceSourceManual
	if err := p.Validate(); err != nil {
		return domain.Price{}, err
	}
	return s.Prices.Create(ctx, p)
}

func (s *Portfolio) GetPrice(ctx context.Context, userID, id int64) (domain.Price, error) {
	return s.Prices.Get(ctx, userID, id)
}

// ListPrices returns the user's prices; assetID 0 means all assets.
func (s *Portfolio) ListPrices(ctx context.Context, userID, assetID int64) ([]domain.Price, error) {
	return s.Prices.List(ctx, userID, assetID)
}

// UpdatePrice forces Source to PriceSourceManual and returns the price as stored.
func (s *Portfolio) UpdatePrice(ctx context.Context, userID int64, p domain.Price) (domain.Price, error) {
	p.UserID = userID
	p.Source = PriceSourceManual
	if err := p.Validate(); err != nil {
		return domain.Price{}, err
	}
	if err := s.Prices.Update(ctx, p); err != nil {
		return domain.Price{}, err
	}
	return p, nil
}

func (s *Portfolio) DeletePrice(ctx context.Context, userID, id int64) error {
	return s.Prices.Delete(ctx, userID, id)
}
