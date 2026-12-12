package usecase

import (
	"context"
	"fmt"
	"log"
	"slices"

	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
)

// RefreshFX walks providers in order, asking each only for the kinds still
// missing. It saves valid quotes for those kinds and stops at the first repo
// failure (quotes already saved stay). A failed provider is skipped. It errors
// naming the kinds no provider covered.
func RefreshFX(ctx context.Context, providers []domain.FXProvider, repo domain.FXRateRepo, kinds []domain.FXKind) error {
	var missing []domain.FXKind
	for _, k := range kinds {
		if !slices.Contains(missing, k) {
			missing = append(missing, k)
		}
	}
	for _, p := range providers {
		if len(missing) == 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("refresh fx: %w", err)
		}
		// Fetch gets a copy: missing is rewritten below.
		quotes, err := p.Fetch(ctx, slices.Clone(missing))
		// If ctx was canceled, report that, not "kinds not covered".
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("refresh fx: %w", ctxErr)
		}
		if err != nil {
			log.Printf("refresh fx: provider %s: %v", p.Name(), err)
			continue
		}
		covered := map[domain.FXKind]bool{}
		for _, q := range quotes {
			if !slices.Contains(missing, q.Kind) {
				continue
			}
			if !q.Buy.IsPositive() || !q.Sell.IsPositive() {
				log.Printf("refresh fx: provider %s: discarding %s quote: %v", p.Name(), q.Kind, domain.ErrInvalidFX)
				continue
			}
			if err := repo.Save(ctx, q); err != nil {
				return fmt.Errorf("refresh fx: save %s from %s: %w", q.Kind, p.Name(), err)
			}
			covered[q.Kind] = true
		}
		missing = slices.DeleteFunc(missing, func(k domain.FXKind) bool { return covered[k] })
	}
	if len(missing) > 0 {
		return fmt.Errorf("refresh fx: kinds not covered by any provider: %v", missing)
	}
	return nil
}
