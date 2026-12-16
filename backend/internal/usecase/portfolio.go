package usecase

import (
	"context"
	"maps"
	"math"
	"strings"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// PriceSourceManual is the Source of every price entered by hand.
const PriceSourceManual = "manual"

// PriceSourceBalanz is the Source of the prices and openings taken from a broker file.
const PriceSourceBalanz = "balanz"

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
	Openings     domain.OpeningRepo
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
	if err := s.checkOpenings(ctx, userID, r); err != nil {
		return domain.TxRecord{}, err
	}
	if isTrade(r) {
		rows, err := s.Transactions.List(ctx, userID, domain.TxFilter{})
		if err != nil {
			return domain.TxRecord{}, err
		}
		// The stored row gets a larger id than any other, so it sorts last among equal executed_at.
		probe := r
		probe.ID = math.MaxInt64
		if err := s.checkPosition(ctx, userID, r.PlatformID, r.AssetID, append(rows, probe)); err != nil {
			return domain.TxRecord{}, err
		}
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
	if err := s.checkOpenings(ctx, userID, r); err != nil {
		return domain.TxRecord{}, err
	}
	if isTrade(r) || isTrade(cur) {
		rows, err := s.Transactions.List(ctx, userID, domain.TxFilter{})
		if err != nil {
			return domain.TxRecord{}, err
		}
		for i := range rows {
			if rows[i].ID == r.ID {
				rows[i] = r
			}
		}
		if isTrade(r) {
			if err := s.checkPosition(ctx, userID, r.PlatformID, r.AssetID, rows); err != nil {
				return domain.TxRecord{}, err
			}
		}
		// Moving or turning a buy away from its position can strand the sells left in it.
		if isTrade(cur) {
			if err := s.checkPosition(ctx, userID, cur.PlatformID, cur.AssetID, rows); err != nil {
				return domain.TxRecord{}, err
			}
		}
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
	cur, err := s.Transactions.Get(ctx, userID, id)
	if err != nil {
		return err
	}
	if cur.Kind == domain.TxBuy {
		rows, err := s.Transactions.List(ctx, userID, domain.TxFilter{})
		if err != nil {
			return err
		}
		var rest []domain.TxRecord
		for _, r := range rows {
			if r.ID != id {
				rest = append(rest, r)
			}
		}
		if err := s.checkPosition(ctx, userID, cur.PlatformID, cur.AssetID, rest); err != nil {
			return err
		}
	}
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

// checkOpenings refuses a buy or sell on or before the as_of of its position's opening.
func (s *Portfolio) checkOpenings(ctx context.Context, userID int64, r domain.TxRecord) error {
	openings, err := s.Openings.List(ctx, userID)
	if err != nil {
		return err
	}
	for _, o := range openings {
		if o.Blocks(r) {
			return domain.ErrConflict
		}
	}
	return nil
}

// checkPosition refuses a position whose sells exceed what it holds. rows are the user's
// transactions after the change; only the trades and openings of (platform, asset) count.
func (s *Portfolio) checkPosition(ctx context.Context, userID, platformID, assetID int64, rows []domain.TxRecord) error {
	openings, err := s.Openings.List(ctx, userID)
	if err != nil {
		return err
	}
	var own []domain.Opening
	for _, o := range openings {
		if o.PlatformID == platformID && o.AssetID == assetID {
			own = append(own, o)
		}
	}
	var trades []domain.TxRecord
	for _, r := range rows {
		if isTrade(r) && r.PlatformID == platformID && r.AssetID == assetID {
			trades = append(trades, r)
		}
	}
	_, err = domain.CalcBalance(own, trades, nil, nil)
	return err
}

// isTrade reports whether r is a buy or a sell, the only kinds that move a position.
func isTrade(r domain.TxRecord) bool { return r.Kind == domain.TxBuy || r.Kind == domain.TxSell }

// catalogKey identifies an asset of the catalog by its normalized ticker, kind and currency.
type catalogKey struct {
	ticker   string
	kind     domain.AssetKind
	currency domain.Currency
}

func catalogOf(ticker string, kind domain.AssetKind, currency domain.Currency) catalogKey {
	return catalogKey{strings.ToUpper(strings.TrimSpace(ticker)), kind, currency}
}

// ImportOpenings reconciles a broker file with the stored openings (domain.Reconcile).
// It sets PlatformID and AssetID of rows: platforms match by trimmed name, and assets
// match the catalog by ticker (trimmed, case-insensitive), kind and currency. A name or
// key shared by two entries matches none. Unmatched rows are reported, never created.
// Nothing is written unless apply is set and the report is not blocked.
func (s *Portfolio) ImportOpenings(ctx context.Context, userID int64, rows []domain.ImportRow, apply bool) (domain.Report, error) {
	// shortcut: the reads run outside the Apply transaction, so a write in between can make
	// the report stale; upgrade by reading inside the transaction once there is more than one user.
	platforms, err := s.Platforms.List(ctx, userID)
	if err != nil {
		return domain.Report{}, err
	}
	assets, err := s.Assets.List(ctx)
	if err != nil {
		return domain.Report{}, err
	}
	openings, err := s.Openings.List(ctx, userID)
	if err != nil {
		return domain.Report{}, err
	}
	txs, err := s.Transactions.List(ctx, userID, domain.TxFilter{})
	if err != nil {
		return domain.Report{}, err
	}
	platformIDs := map[string]int64{}
	for _, p := range platforms {
		name := strings.TrimSpace(p.Name)
		if _, dup := platformIDs[name]; dup {
			platformIDs[name] = 0
		} else {
			platformIDs[name] = p.ID
		}
	}
	assetIDs := map[catalogKey]int64{}
	for _, a := range assets {
		k := catalogOf(a.Ticker, a.Kind, a.Currency)
		if _, dup := assetIDs[k]; dup {
			assetIDs[k] = 0
		} else {
			assetIDs[k] = a.ID
		}
	}
	for i := range rows {
		rows[i].PlatformID = platformIDs[rows[i].Platform]
		rows[i].AssetID = assetIDs[catalogOf(rows[i].Ticker, rows[i].Kind, rows[i].Currency)]
	}
	plan, rep := domain.Reconcile(openings, txs, rows)
	if !apply || rep.Blocked() {
		return rep, nil
	}
	for i := range plan.Upserts {
		plan.Upserts[i].UserID, plan.Upserts[i].Source = userID, PriceSourceBalanz
	}
	for i := range plan.Prices {
		plan.Prices[i].UserID, plan.Prices[i].Source = userID, PriceSourceBalanz
	}
	if err := s.Openings.Apply(ctx, userID, plan.Upserts, plan.Prices); err != nil {
		return domain.Report{}, err
	}
	rep.Applied = true
	return rep, nil
}
