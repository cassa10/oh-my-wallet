package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// OpeningRepo implements domain.OpeningRepo.
type OpeningRepo struct{ pool *pgxpool.Pool }

var _ domain.OpeningRepo = (*OpeningRepo)(nil)

func NewOpeningRepo(pool *pgxpool.Pool) *OpeningRepo { return &OpeningRepo{pool: pool} }

func (r *OpeningRepo) List(ctx context.Context, userID int64) ([]domain.Opening, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT user_id, platform_id, asset_id, quantity, average_cost, cost_currency, as_of, source
		FROM opening_positions WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, wrapErr("list openings", err, nil)
	}
	defer rows.Close()
	out := []domain.Opening{}
	for rows.Next() {
		var o domain.Opening
		var cost decimal.NullDecimal
		if err := rows.Scan(&o.UserID, &o.PlatformID, &o.AssetID, &o.Quantity, &cost, &o.CostCurrency, &o.AsOf, &o.Source); err != nil {
			return nil, wrapErr("list openings", err, nil)
		}
		if cost.Valid {
			c := cost.Decimal
			o.AverageCost = &c
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("list openings", err, nil)
	}
	return out, nil
}

// Apply writes the upserts and the prices in one transaction. user_id comes from
// userID, never from the rows.
func (r *OpeningRepo) Apply(ctx context.Context, userID int64, upserts []domain.Opening, prices []domain.Price) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("apply openings: begin: %w", err)
	}
	defer tx.Rollback(ctx) // no-op once committed
	// A foreign key violation means the platform or asset is gone since the report was read.
	for _, o := range upserts {
		if _, err := tx.Exec(ctx, `
			INSERT INTO opening_positions (user_id, platform_id, asset_id, quantity, average_cost, cost_currency, as_of, source)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (user_id, platform_id, asset_id) DO UPDATE SET
				quantity = EXCLUDED.quantity, average_cost = EXCLUDED.average_cost,
				cost_currency = EXCLUDED.cost_currency, as_of = EXCLUDED.as_of, source = EXCLUDED.source`,
			userID, o.PlatformID, o.AssetID, o.Quantity, o.AverageCost, o.CostCurrency, o.AsOf, o.Source); err != nil {
			return wrapErr("apply openings", err, domain.ErrConflict)
		}
	}
	for _, p := range prices {
		if _, err := tx.Exec(ctx, `
			INSERT INTO prices (user_id, asset_id, price, currency, source, quoted_at)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (user_id, asset_id, source, quoted_at) DO UPDATE SET price = EXCLUDED.price, currency = EXCLUDED.currency`,
			userID, p.AssetID, p.Price, p.Currency, p.Source, p.QuotedAt); err != nil {
			return wrapErr("apply openings: price", err, domain.ErrConflict)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("apply openings: commit: %w", err)
	}
	return nil
}
