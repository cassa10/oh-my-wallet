package usecase

import (
	"context"
	"log"
	"time"
)

// FXJob refreshes FX quotes now, then Interval after each cycle ends (retries included). Interval must be > 0. A failed
// refresh gets at most len(Retries) retries after the first failure, stopping at the first success.
// Wait must return false if ctx is canceled during a delay. Jitter, if set,
// applies to Retries delays only; Interval is never jittered.
type FXJob struct {
	Refresh  func(ctx context.Context) error
	Interval time.Duration
	Retries  []time.Duration
	Wait     func(ctx context.Context, d time.Duration) bool
	Jitter   func(d time.Duration) time.Duration
}

// Run blocks until ctx is canceled. Refresh errors are logged (except when ctx is canceled), not returned.
func (j FXJob) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if !j.refreshWithRetries(ctx) {
			return
		}
		if !j.Wait(ctx, j.Interval) {
			return
		}
	}
}

// refreshWithRetries returns false if ctx is canceled.
func (j FXJob) refreshWithRetries(ctx context.Context) bool {
	for attempt := 0; ; attempt++ {
		err := j.Refresh(ctx)
		if err == nil {
			return true
		}
		// ctx ended during Refresh: stop without logging it as a failure.
		if ctx.Err() != nil {
			return false
		}
		log.Printf("refresh fx job: %v", err)
		if attempt == len(j.Retries) {
			return true
		}
		delay := j.Retries[attempt]
		if j.Jitter != nil {
			delay = j.Jitter(delay)
		}
		if !j.Wait(ctx, delay) || ctx.Err() != nil {
			return false
		}
	}
}
