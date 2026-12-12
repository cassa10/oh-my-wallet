package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// FXRateRepo implements domain.FXRateRepo. NUMERIC maps to decimal.Decimal
// through its driver.Valuer / sql.Scanner, which pgx v5 supports natively.
type FXRateRepo struct{ pool *pgxpool.Pool }

var _ domain.FXRateRepo = (*FXRateRepo)(nil)

func NewFXRateRepo(pool *pgxpool.Pool) *FXRateRepo { return &FXRateRepo{pool: pool} }

func (r *FXRateRepo) Save(ctx context.Context, q domain.FXQuote) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO fx_rates (kind, buy, sell, source, quoted_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (kind, source, quoted_at) DO UPDATE SET buy = EXCLUDED.buy, sell = EXCLUDED.sell`,
		q.Kind, q.Buy, q.Sell, q.Source, q.QuotedAt)
	if err != nil {
		return fmt.Errorf("save fx rate: %w", err)
	}
	return nil
}

func (r *FXRateRepo) Latest(ctx context.Context, kind domain.FXKind) (domain.FXQuote, error) {
	q := domain.FXQuote{Kind: kind}
	err := r.pool.QueryRow(ctx, `
		SELECT buy, sell, source, quoted_at FROM fx_rates
		WHERE kind = $1 ORDER BY quoted_at DESC, id DESC LIMIT 1`, kind).
		Scan(&q.Buy, &q.Sell, &q.Source, &q.QuotedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FXQuote{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.FXQuote{}, fmt.Errorf("latest fx rate: %w", err)
	}
	return q, nil
}
