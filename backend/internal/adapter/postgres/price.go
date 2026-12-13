package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// PriceRepo implements domain.PriceRepo.
type PriceRepo struct{ pool *pgxpool.Pool }

var _ domain.PriceRepo = (*PriceRepo)(nil)

func NewPriceRepo(pool *pgxpool.Pool) *PriceRepo { return &PriceRepo{pool: pool} }

const priceCols = `id, user_id, asset_id, price, currency, source, quoted_at`

func scanPrice(row rowScanner) (domain.Price, error) {
	var p domain.Price
	err := row.Scan(&p.ID, &p.UserID, &p.AssetID, &p.Price, &p.Currency, &p.Source, &p.QuotedAt)
	return p, err
}

func (r *PriceRepo) Create(ctx context.Context, p domain.Price) (domain.Price, error) {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO prices (user_id, asset_id, price, currency, source, quoted_at)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		p.UserID, p.AssetID, p.Price, p.Currency, p.Source, p.QuotedAt).Scan(&p.ID)
	if err != nil {
		return domain.Price{}, wrapErr("create price", err, domain.ErrNotFound)
	}
	return p, nil
}

func (r *PriceRepo) Get(ctx context.Context, userID, id int64) (domain.Price, error) {
	p, err := scanPrice(r.pool.QueryRow(ctx,
		`SELECT `+priceCols+` FROM prices WHERE id = $1 AND user_id = $2`, id, userID))
	if err != nil {
		return domain.Price{}, wrapErr("get price", err, nil)
	}
	return p, nil
}

func (r *PriceRepo) List(ctx context.Context, userID, assetID int64) ([]domain.Price, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+priceCols+` FROM prices
		WHERE user_id = $1 AND ($2::bigint = 0 OR asset_id = $2)
		ORDER BY quoted_at DESC, id DESC`, userID, assetID)
	if err != nil {
		return nil, wrapErr("list prices", err, nil)
	}
	defer rows.Close()
	out := []domain.Price{}
	for rows.Next() {
		p, err := scanPrice(rows)
		if err != nil {
			return nil, wrapErr("list prices", err, nil)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("list prices", err, nil)
	}
	return out, nil
}

func (r *PriceRepo) Update(ctx context.Context, p domain.Price) error {
	return execOne(ctx, r.pool, "update price", domain.ErrNotFound, `
		UPDATE prices SET asset_id = $3, price = $4, currency = $5, source = $6, quoted_at = $7
		WHERE id = $1 AND user_id = $2`,
		p.ID, p.UserID, p.AssetID, p.Price, p.Currency, p.Source, p.QuotedAt)
}

func (r *PriceRepo) Delete(ctx context.Context, userID, id int64) error {
	return execOne(ctx, r.pool, "delete price", domain.ErrConflict,
		`DELETE FROM prices WHERE id = $1 AND user_id = $2`, id, userID)
}
