package http

import (
	"errors"
	"net/http"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
	"github.com/cassa10/oh-my-wallet/backend/internal/usecase"
)

func getBalance(p *usecase.Portfolio) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := p.Balance(r.Context(), userID(r))
		if errors.Is(err, domain.ErrSellExceedsPosition) {
			writeJSON(w, http.StatusUnprocessableEntity, errBody(err.Error()))
			return
		}
		if err != nil {
			writeErr(w, r, err)
			return
		}
		positions := []map[string]any{}
		cash := []map[string]any{}
		missing := []map[string]any{}
		totals := map[domain.FXKind]any{}
		fx := map[domain.FXKind]any{}
		for _, h := range b.Positions {
			var price *priceDTO
			if h.Price != nil {
				dto := newPriceDTO(*h.Price)
				price = &dto
			} else {
				missing = append(missing, map[string]any{"type": "price", "platform_id": h.PlatformID, "asset_id": h.AssetID})
			}
			sales := []map[string]any{}
			for _, s := range h.Sales {
				sales = append(sales, map[string]any{"executed_at": s.Date.UTC(), "quantity": s.Quantity, "remaining": s.Remaining})
			}
			positions = append(positions, map[string]any{"platform_id": h.PlatformID, "asset_id": h.AssetID, "quantity": h.Quantity, "average_cost": h.AvgCost, "cost_currency": h.CostCurrency, "price": price, "sales": sales})
		}
		for _, c := range b.Cash {
			cash = append(cash, map[string]any{"platform_id": c.PlatformID, "currency": c.Currency, "amount": c.Amount})
		}
		for _, k := range []domain.FXKind{domain.FXOficial, domain.FXMEP, domain.FXCCL, domain.FXCripto} {
			t := b.Totals[k]
			totals[k] = map[string]any{"ars": t.ARS, "usd": t.USD}
			if q, ok := b.Quotes[k]; ok {
				fx[k] = map[string]any{"buy": q.Buy, "sell": q.Sell, "source": q.Source, "quoted_at": q.QuotedAt}
			} else {
				missing = append(missing, map[string]any{"type": "fx", "kind": k})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"positions": positions, "cash": cash, "totals": totals, "fx": fx, "missing": missing})
	}
}
