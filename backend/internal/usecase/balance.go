package usecase

import (
	"context"
	"errors"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

func (s *Portfolio) Balance(ctx context.Context, userID int64) (domain.Balance, error) {
	rows, err := s.Transactions.List(ctx, userID, domain.TxFilter{})
	if err != nil {
		return domain.Balance{}, err
	}
	prices, err := s.Prices.List(ctx, userID, 0)
	if err != nil {
		return domain.Balance{}, err
	}
	openings, err := s.Openings.List(ctx, userID)
	if err != nil {
		return domain.Balance{}, err
	}
	quotes := map[domain.FXKind]domain.FXQuote{}
	for _, k := range []domain.FXKind{domain.FXOficial, domain.FXMEP, domain.FXCCL, domain.FXCripto} {
		q, err := s.FX.Latest(ctx, k)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return domain.Balance{}, err
		}
		quotes[k] = q
	}
	return domain.CalcBalance(openings, rows, prices, quotes)
}
