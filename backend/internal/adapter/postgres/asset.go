package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// AssetRepo implements domain.AssetRepo (global catalog, no user scope).
type AssetRepo struct{ pool *pgxpool.Pool }

var _ domain.AssetRepo = (*AssetRepo)(nil)

func NewAssetRepo(pool *pgxpool.Pool) *AssetRepo { return &AssetRepo{pool: pool} }

// NULL ratio and underlying read back as zero values.
const assetCols = `id, ticker, kind, currency, COALESCE(cedear_ratio, 0), COALESCE(underlying, '')`

// assetRatio is what is stored: only a cedear has a ratio; zero becomes NULL (via NULLIF).
func assetRatio(a domain.Asset) decimal.Decimal {
	if a.Kind != domain.AssetCedear {
		return decimal.Zero
	}
	return a.CedearRatio
}

func scanAsset(row rowScanner) (domain.Asset, error) {
	var a domain.Asset
	err := row.Scan(&a.ID, &a.Ticker, &a.Kind, &a.Currency, &a.CedearRatio, &a.Underlying)
	return a, err
}

func (r *AssetRepo) Create(ctx context.Context, a domain.Asset) (domain.Asset, error) {
	a.CedearRatio = assetRatio(a) // return what is stored, same as Get
	err := r.pool.QueryRow(ctx, `
		INSERT INTO assets (ticker, kind, currency, cedear_ratio, underlying)
		VALUES ($1, $2, $3, NULLIF($4::numeric, 0), NULLIF($5, '')) RETURNING id`,
		a.Ticker, a.Kind, a.Currency, a.CedearRatio, a.Underlying).Scan(&a.ID)
	if err != nil {
		return domain.Asset{}, wrapErr("create asset", err, domain.ErrNotFound)
	}
	return a, nil
}

func (r *AssetRepo) Get(ctx context.Context, id int64) (domain.Asset, error) {
	a, err := scanAsset(r.pool.QueryRow(ctx, `SELECT `+assetCols+` FROM assets WHERE id = $1`, id))
	if err != nil {
		return domain.Asset{}, wrapErr("get asset", err, nil)
	}
	return a, nil
}

func (r *AssetRepo) List(ctx context.Context) ([]domain.Asset, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+assetCols+` FROM assets ORDER BY id`)
	if err != nil {
		return nil, wrapErr("list assets", err, nil)
	}
	defer rows.Close()
	out := []domain.Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, wrapErr("list assets", err, nil)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("list assets", err, nil)
	}
	return out, nil
}

func (r *AssetRepo) Update(ctx context.Context, a domain.Asset) error {
	return execOne(ctx, r.pool, "update asset", domain.ErrNotFound, `
		UPDATE assets SET ticker = $2, kind = $3, currency = $4, cedear_ratio = NULLIF($5::numeric, 0), underlying = NULLIF($6, '')
		WHERE id = $1`,
		a.ID, a.Ticker, a.Kind, a.Currency, assetRatio(a), a.Underlying)
}

func (r *AssetRepo) Delete(ctx context.Context, id int64) error {
	return execOne(ctx, r.pool, "delete asset", domain.ErrConflict, `DELETE FROM assets WHERE id = $1`, id)
}
