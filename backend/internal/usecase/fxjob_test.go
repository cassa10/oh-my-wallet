package usecase

import (
	"bytes"
	"context"
	"errors"
	"log"
	"slices"
	"testing"
	"time"
)

var errBoom = errors.New("boom")

// jobHarness fakes Refresh and Wait for FXJob. Refresh returns errs[i] on call i
// and succeeds past the end. Wait records each delay; on its stopAt-th call it
// cancels ctx and returns false, simulating a Wait that returns false on cancel.
type jobHarness struct {
	errs   []error
	stopAt int
	calls  int
	waits  []time.Duration
}

func (h *jobHarness) run(t *testing.T, job FXJob) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	job.Refresh = func(context.Context) error {
		i := h.calls
		h.calls++
		if h.calls > 20 {
			t.Fatalf("Refresh called %d times: stopAt never reached?", h.calls)
		}
		if i < len(h.errs) {
			return h.errs[i]
		}
		return nil
	}
	job.Wait = func(_ context.Context, d time.Duration) bool {
		h.waits = append(h.waits, d)
		if len(h.waits) == h.stopAt {
			cancel()
			return false
		}
		return true
	}
	job.Run(ctx)
}

func TestFXJobRefreshesNowThenWaitsInterval(t *testing.T) {
	h := &jobHarness{stopAt: 1}
	h.run(t, FXJob{Interval: time.Minute})

	if h.calls != 1 {
		t.Fatalf("calls = %d, want 1 refresh before the first wait", h.calls)
	}
	if want := []time.Duration{time.Minute}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobRetriesOnceThenWaitsInterval(t *testing.T) {
	h := &jobHarness{errs: []error{errBoom}, stopAt: 2}
	h.run(t, FXJob{Interval: time.Minute, Retries: []time.Duration{time.Second, 2 * time.Second}})

	if h.calls != 2 {
		t.Fatalf("calls = %d, want 2", h.calls)
	}
	if want := []time.Duration{time.Second, time.Minute}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobExhaustsRetriesThenWaitsInterval(t *testing.T) {
	h := &jobHarness{errs: []error{errBoom, errBoom, errBoom}, stopAt: 3}
	h.run(t, FXJob{Interval: time.Minute, Retries: []time.Duration{time.Second, 2 * time.Second}})

	if h.calls != 3 {
		t.Fatalf("calls = %d, want 1 + len(Retries) = 3", h.calls)
	}
	if want := []time.Duration{time.Second, 2 * time.Second, time.Minute}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobSuccessRestartsRetries(t *testing.T) {
	// Fails twice, recovers, fails again: the new failure starts at Retries[0].
	h := &jobHarness{errs: []error{errBoom, errBoom, nil, errBoom}, stopAt: 4}
	h.run(t, FXJob{Interval: time.Minute, Retries: []time.Duration{time.Second, 2 * time.Second}})

	if h.calls != 4 {
		t.Fatalf("calls = %d, want 4", h.calls)
	}
	if want := []time.Duration{time.Second, 2 * time.Second, time.Minute, time.Second}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobFailureAfterIntervalRestartsRetries(t *testing.T) {
	// Exhausts Retries, waits Interval, then the next failure starts at Retries[0].
	h := &jobHarness{errs: []error{errBoom, errBoom, errBoom, errBoom}, stopAt: 4}
	h.run(t, FXJob{Interval: time.Minute, Retries: []time.Duration{time.Second, 2 * time.Second}})

	if h.calls != 4 {
		t.Fatalf("calls = %d, want 4", h.calls)
	}
	if want := []time.Duration{time.Second, 2 * time.Second, time.Minute, time.Second}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobJitterAppliesToRetriesOnly(t *testing.T) {
	h := &jobHarness{errs: []error{errBoom, errBoom}, stopAt: 3}
	h.run(t, FXJob{
		Interval: time.Minute,
		Retries:  []time.Duration{time.Second, 2 * time.Second},
		Jitter:   func(d time.Duration) time.Duration { return 2 * d },
	})

	if want := []time.Duration{2 * time.Second, 4 * time.Second, time.Minute}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobNoRetriesWaitsInterval(t *testing.T) {
	h := &jobHarness{errs: []error{errBoom}, stopAt: 1}
	h.run(t, FXJob{Interval: time.Minute})

	if h.calls != 1 {
		t.Fatalf("calls = %d, want 1", h.calls)
	}
	if want := []time.Duration{time.Minute}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobCanceledDuringWait(t *testing.T) {
	h := &jobHarness{errs: []error{errBoom}, stopAt: 1}
	h.run(t, FXJob{Interval: time.Minute, Retries: []time.Duration{time.Second}})

	if h.calls != 1 {
		t.Fatalf("calls = %d, want 1 (no Refresh after Wait returned false)", h.calls)
	}
	if want := []time.Duration{time.Second}; !slices.Equal(h.waits, want) {
		t.Fatalf("waits = %v, want %v", h.waits, want)
	}
}

func TestFXJobCanceledDuringRefresh(t *testing.T) {
	orig := log.Writer()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(orig) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls, waits := 0, 0
	job := FXJob{
		Interval: time.Minute,
		Retries:  []time.Duration{time.Second},
		Refresh: func(c context.Context) error {
			calls++
			if calls > 20 {
				t.Fatalf("Refresh called %d times: loop not stopping?", calls)
			}
			cancel()
			return c.Err()
		},
		Wait: func(context.Context, time.Duration) bool {
			waits++
			return true
		},
	}
	job.Run(ctx)

	if calls != 1 || waits != 0 {
		t.Fatalf("calls = %d, waits = %d, want 1 and 0", calls, waits)
	}
	if logs.Len() != 0 {
		t.Fatalf("logged %q, want no log for a refresh canceled by ctx", logs.String())
	}
}

func TestFXJobNoRefreshAfterWaitTrueOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	job := FXJob{
		Interval: time.Minute,
		Retries:  []time.Duration{time.Second},
		Refresh: func(context.Context) error {
			calls++
			if calls > 20 {
				t.Fatalf("Refresh called %d times: loop not stopping?", calls)
			}
			return errBoom
		},
		Wait: func(context.Context, time.Duration) bool {
			cancel()
			return true
		},
	}
	job.Run(ctx)

	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (no Refresh after ctx canceled during Wait)", calls)
	}
}

func TestFXJobNoRefreshAfterIntervalWaitTrueOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	job := FXJob{
		Interval: time.Minute,
		Refresh: func(context.Context) error {
			calls++
			if calls > 20 {
				t.Fatalf("Refresh called %d times: loop not stopping?", calls)
			}
			return nil
		},
		Wait: func(context.Context, time.Duration) bool {
			cancel()
			return true
		},
	}
	job.Run(ctx)

	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (no Refresh after ctx canceled during Interval wait)", calls)
	}
}

func TestFXJobCanceledBeforeRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	job := FXJob{
		Refresh: func(context.Context) error {
			calls++
			return nil
		},
		Wait: func(context.Context, time.Duration) bool { return false },
	}
	job.Run(ctx)

	if calls != 0 {
		t.Fatalf("calls = %d, want 0 with ctx already canceled", calls)
	}
}
