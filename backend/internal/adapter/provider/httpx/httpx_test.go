package httpx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock replaces time: Sleep only records and advances the clock.
type fakeClock struct {
	now    time.Time
	sleeps []time.Duration
}

func (f *fakeClock) Now() time.Time { return f.now }

func (f *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.sleeps = append(f.sleeps, d)
	f.now = f.now.Add(d)
	return nil
}

func newFake() *fakeClock {
	return &fakeClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

// newClient wires the fake clock, no-op jitter and no rate limit unless o says otherwise.
func newClient(f *fakeClock, o Options) *Client {
	if o.MinInterval == 0 {
		o.MinInterval = -1
	}
	o.Now = f.Now
	if o.Sleep == nil {
		o.Sleep = f.Sleep
	}
	o.Jitter = func(d time.Duration) time.Duration { return d }
	return New(o)
}

// serve starts a test server; h gets the 1-based request number.
func serve(t *testing.T, h func(n int, w http.ResponseWriter, r *http.Request)) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(int(hits.Add(1)), w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func status(code int) func(int, http.ResponseWriter, *http.Request) {
	return func(_ int, w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func wantSleeps(t *testing.T, f *fakeClock, want ...time.Duration) {
	t.Helper()
	if !slices.Equal(f.sleeps, want) {
		t.Errorf("sleeps = %v, want %v", f.sleeps, want)
	}
}

func TestGetOK(t *testing.T) {
	var ua string
	srv, hits := serve(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("ok"))
	})
	f := newFake()
	body, err := newClient(f, Options{}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want ok", body)
	}
	if ua != "oh-my-wallet/0.1" {
		t.Errorf("User-Agent = %q", ua)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1", hits.Load())
	}
	wantSleeps(t, f)
}

func TestRetries500ThenOK(t *testing.T) {
	srv, hits := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	f := newFake()
	body, err := newClient(f, Options{MaxAttempts: 3, BaseBackoff: time.Second, MaxBackoff: time.Minute}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok" || hits.Load() != 2 {
		t.Errorf("body = %q hits = %d, want ok and 2", body, hits.Load())
	}
	wantSleeps(t, f, time.Second)
}

func TestMaxAttemptsExhausted(t *testing.T) {
	srv, hits := serve(t, status(http.StatusBadGateway))
	f := newFake()
	c := newClient(f, Options{MaxAttempts: 4, BaseBackoff: time.Second, MaxBackoff: 3 * time.Second})
	_, err := c.Get(context.Background(), srv.URL)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusBadGateway {
		t.Fatalf("err = %v, want StatusError 502", err)
	}
	if hits.Load() != 4 {
		t.Errorf("hits = %d, want 4", hits.Load())
	}
	// exponential 1s, 2s, then capped at MaxBackoff; no sleep after the last attempt
	wantSleeps(t, f, time.Second, 2*time.Second, 3*time.Second)
}

func TestNoRetryOn404(t *testing.T) {
	srv, hits := serve(t, status(http.StatusNotFound))
	f := newFake()
	_, err := newClient(f, Options{MaxAttempts: 3}).Get(context.Background(), srv.URL)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusNotFound {
		t.Fatalf("err = %v, want StatusError 404", err)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1", hits.Load())
	}
	wantSleeps(t, f)
}

func TestNetworkErrorRetries(t *testing.T) {
	srv, _ := serve(t, status(http.StatusOK))
	srv.Close()
	f := newFake()
	_, err := newClient(f, Options{MaxAttempts: 2, BaseBackoff: time.Second}).Get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("want error")
	}
	var se *StatusError
	if errors.As(err, &se) {
		t.Errorf("err = %v, want a network error", err)
	}
	wantSleeps(t, f, time.Second)
}

func TestRetryAfterSeconds(t *testing.T) {
	srv, _ := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	f := newFake()
	_, err := newClient(f, Options{MaxAttempts: 2, BaseBackoff: time.Second, MaxBackoff: time.Minute}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	wantSleeps(t, f, 7*time.Second)
}

func TestRetryAfterHTTPDate(t *testing.T) {
	f := newFake()
	retryAt := f.Now().Add(9 * time.Second).Format(http.TimeFormat)
	srv, _ := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", retryAt)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	_, err := newClient(f, Options{MaxAttempts: 2, BaseBackoff: time.Second, MaxBackoff: time.Minute}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	wantSleeps(t, f, 9*time.Second)
}

func TestRetryAfterCappedAtMaxBackoff(t *testing.T) {
	srv, _ := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	f := newFake()
	_, err := newClient(f, Options{MaxAttempts: 2, BaseBackoff: time.Second, MaxBackoff: 5 * time.Second}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	wantSleeps(t, f, 5*time.Second)
}

func TestBreakerOpensAndBlocks(t *testing.T) {
	srv, hits := serve(t, status(http.StatusInternalServerError))
	f := newFake()
	c := newClient(f, Options{MaxAttempts: 1, BreakerThreshold: 2, BreakerCooldown: time.Minute})
	for range 2 {
		if _, err := c.Get(context.Background(), srv.URL); errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("breaker opened too early: %v", err)
		}
	}
	if _, err := c.Get(context.Background(), srv.URL); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("err = %v, want ErrCircuitOpen", err)
	}
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2 (open breaker must not hit the server)", hits.Load())
	}
}

func TestBreakerHalfOpenSuccessCloses(t *testing.T) {
	srv, hits := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	f := newFake()
	c := newClient(f, Options{MaxAttempts: 1, BreakerThreshold: 2, BreakerCooldown: time.Minute})
	for range 2 {
		_, _ = c.Get(context.Background(), srv.URL)
	}
	f.now = f.now.Add(time.Minute) // cooldown elapsed
	for range 2 {                  // probe succeeds, breaker closed again
		if _, err := c.Get(context.Background(), srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 4 {
		t.Errorf("hits = %d, want 4", hits.Load())
	}
}

func TestBreakerHalfOpenFailureReopens(t *testing.T) {
	srv, hits := serve(t, status(http.StatusInternalServerError))
	f := newFake()
	c := newClient(f, Options{MaxAttempts: 1, BreakerThreshold: 2, BreakerCooldown: time.Minute})
	for range 2 {
		_, _ = c.Get(context.Background(), srv.URL)
	}
	f.now = f.now.Add(time.Minute)
	if _, err := c.Get(context.Background(), srv.URL); errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("half-open must allow one attempt: %v", err)
	}
	if _, err := c.Get(context.Background(), srv.URL); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("err = %v, want ErrCircuitOpen after failed probe", err)
	}
	if hits.Load() != 3 {
		t.Errorf("hits = %d, want 3", hits.Load())
	}
}

func TestMinIntervalSleepsBetweenRequests(t *testing.T) {
	srv, _ := serve(t, status(http.StatusOK))
	f := newFake()
	c := newClient(f, Options{MinInterval: 2 * time.Second})
	for range 2 {
		if _, err := c.Get(context.Background(), srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	wantSleeps(t, f, 2*time.Second) // none before the 1st request
	f.now = f.now.Add(5 * time.Second)
	if _, err := c.Get(context.Background(), srv.URL); err != nil {
		t.Fatal(err)
	}
	wantSleeps(t, f, 2*time.Second) // interval already elapsed: no extra sleep
}

func TestContextCanceled(t *testing.T) {
	t.Run("before request", func(t *testing.T) {
		srv, hits := serve(t, status(http.StatusOK))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := newClient(newFake(), Options{}).Get(ctx, srv.URL)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
		if hits.Load() != 0 {
			t.Errorf("hits = %d, want 0", hits.Load())
		}
	})
	t.Run("during backoff", func(t *testing.T) {
		srv, hits := serve(t, status(http.StatusInternalServerError))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		sleep := func(ctx context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		}
		_, err := newClient(newFake(), Options{MaxAttempts: 3, BaseBackoff: time.Second, Sleep: sleep}).Get(ctx, srv.URL)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
		if hits.Load() != 1 {
			t.Errorf("hits = %d, want 1", hits.Load())
		}
	})
}

func TestMinIntervalDefault(t *testing.T) {
	srv, _ := serve(t, status(http.StatusOK))
	getTwice := func(t *testing.T, o Options) *fakeClock {
		t.Helper()
		f := newFake()
		o.Now, o.Sleep = f.Now, f.Sleep // not newClient: it would override MinInterval 0
		c := New(o)
		for range 2 {
			if _, err := c.Get(context.Background(), srv.URL); err != nil {
				t.Fatal(err)
			}
		}
		return f
	}
	t.Run("zero means 1s", func(t *testing.T) {
		wantSleeps(t, getTwice(t, Options{}), time.Second)
	})
	t.Run("negative disables", func(t *testing.T) {
		wantSleeps(t, getTwice(t, Options{MinInterval: -1}))
	})
}

func TestBreakerCountsAuthFailuresNotOther4xx(t *testing.T) {
	for _, tc := range []struct {
		code  int
		opens bool
	}{
		{http.StatusUnauthorized, true},
		{http.StatusForbidden, true},
		{http.StatusBadRequest, false},
		{http.StatusNotFound, false},
		{http.StatusUnprocessableEntity, false},
	} {
		t.Run(strconv.Itoa(tc.code), func(t *testing.T) {
			srv, hits := serve(t, status(tc.code))
			f := newFake()
			c := newClient(f, Options{MaxAttempts: 3, BreakerThreshold: 2})
			for range 2 {
				_, _ = c.Get(context.Background(), srv.URL)
			}
			_, err := c.Get(context.Background(), srv.URL)
			if got := errors.Is(err, ErrCircuitOpen); got != tc.opens {
				t.Errorf("breaker open = %v, want %v (err = %v)", got, tc.opens, err)
			}
			want := int32(3)
			if tc.opens {
				want = 2
			}
			if hits.Load() != want {
				t.Errorf("hits = %d, want %d (no retries)", hits.Load(), want)
			}
			wantSleeps(t, f)
		})
	}
}

func TestParseRetryAfter(t *testing.T) {
	f := newFake()
	c := newClient(f, Options{})
	for v, want := range map[string]time.Duration{
		"7":                     7 * time.Second,
		"0":                     0,
		"-1":                    0,
		"-10000000000":          0,
		"99999999999":           24 * time.Hour,
		"9999999999999999999":   24 * time.Hour, // 19 digits: Atoi out of range
		"99999999999999999999":  24 * time.Hour,
		"-99999999999999999999": 0,
		f.Now().Add(-time.Hour).Format(http.TimeFormat):      0,
		f.Now().Add(9 * time.Second).Format(http.TimeFormat): 9 * time.Second,
		"junk": 0,
		"":     0,
	} {
		if got := c.parseRetryAfter(v); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestRetryAfterNegativeFallsBackToBackoff(t *testing.T) {
	srv, _ := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", "-10000000000")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	f := newFake()
	_, err := newClient(f, Options{MaxAttempts: 2, BaseBackoff: time.Second, MaxBackoff: time.Minute}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	wantSleeps(t, f, time.Second)
}

func TestNoBackoffSleepOnceBreakerOpens(t *testing.T) {
	srv, hits := serve(t, status(http.StatusInternalServerError))
	f := newFake()
	c := newClient(f, Options{MaxAttempts: 5, BaseBackoff: time.Second, BreakerThreshold: 2})
	_, err := c.Get(context.Background(), srv.URL)
	var se *StatusError
	if !errors.Is(err, ErrCircuitOpen) || !errors.As(err, &se) || se.Code != http.StatusInternalServerError {
		t.Fatalf("err = %v, want ErrCircuitOpen wrapping the last StatusError 500", err)
	}
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2", hits.Load())
	}
	wantSleeps(t, f, time.Second) // only the backoff before the attempt that opened the breaker
}

func TestBreakerOpenedWhileThrottledBlocksRequest(t *testing.T) {
	srv, hits := serve(t, status(http.StatusOK))
	host := strings.TrimPrefix(srv.URL, "http://")
	f := newFake()
	var c *Client
	sleep := func(ctx context.Context, d time.Duration) error {
		for range 2 {
			c.record(host, false) // other requests fail and open the breaker while this one waits for its slot
		}
		return f.Sleep(ctx, d)
	}
	c = newClient(f, Options{MinInterval: 2 * time.Second, BreakerThreshold: 2, BreakerCooldown: time.Minute, Sleep: sleep})
	if _, err := c.Get(context.Background(), srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(context.Background(), srv.URL); !errors.Is(err, ErrCircuitOpen) {
		t.Errorf("err = %v, want ErrCircuitOpen", err)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1 (breaker opened while waiting: no request)", hits.Load())
	}
}

func TestBreakerRejectionKeepsLastError(t *testing.T) {
	srv, hits := serve(t, status(http.StatusInternalServerError))
	host := strings.TrimPrefix(srv.URL, "http://")
	f := newFake()
	var c *Client
	sleep := func(ctx context.Context, d time.Duration) error {
		c.record(host, false) // breaker opens while this Get backs off
		return f.Sleep(ctx, d)
	}
	c = newClient(f, Options{MaxAttempts: 3, BaseBackoff: time.Second, BreakerThreshold: 2, Sleep: sleep})
	_, err := c.Get(context.Background(), srv.URL)
	var se *StatusError
	if !errors.Is(err, ErrCircuitOpen) || !errors.As(err, &se) || se.Code != http.StatusInternalServerError {
		t.Errorf("err = %v, want ErrCircuitOpen wrapping the last StatusError 500", err)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1", hits.Load())
	}
}

func TestPermanentErrorsDoNotResetBreakerStreak(t *testing.T) {
	for _, tc := range []struct {
		name  string
		serve func(w http.ResponseWriter, r *http.Request)
	}{
		{"redirect refused", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://other.test/", http.StatusFound)
		}},
		{"body too large", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, maxBody+1)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, hits := serve(t, func(n int, w http.ResponseWriter, r *http.Request) {
				if n == 3 {
					tc.serve(w, r)
					return
				}
				w.WriteHeader(http.StatusInternalServerError)
			})
			c := newClient(newFake(), Options{MaxAttempts: 1, BreakerThreshold: 3, BreakerCooldown: time.Minute})
			for range 4 { // 500, 500, permanent error, 500: three real failures
				_, _ = c.Get(context.Background(), srv.URL)
			}
			if _, err := c.Get(context.Background(), srv.URL); !errors.Is(err, ErrCircuitOpen) {
				t.Errorf("err = %v, want ErrCircuitOpen: the permanent error must not reset the failure streak", err)
			}
			if hits.Load() != 4 {
				t.Errorf("hits = %d, want 4", hits.Load())
			}
		})
	}
}

// countingBody records how much of a response body the client consumed.
type countingBody struct {
	r io.Reader
	n int
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.n += n
	return n, err
}

func (b *countingBody) Close() error { return nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A fake transport counts the bytes read, which shows that the client itself
// drains a non-2xx body, and only up to 4 KiB.
func TestNon2xxBodyDrainedUpTo4KiB(t *testing.T) {
	for _, tc := range []struct{ size, wantRead int }{{3 << 10, 3 << 10}, {10 << 10, 4 << 10}} {
		body := &countingBody{r: bytes.NewReader(make([]byte, tc.size))}
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusInternalServerError, Header: http.Header{}, Body: body, Request: r}, nil
		})
		c := newClient(newFake(), Options{HTTPClient: &http.Client{Transport: rt}, MaxAttempts: 1})
		if _, err := c.Get(context.Background(), "http://example.test/"); err == nil {
			t.Fatal("want error")
		}
		if body.n != tc.wantRead {
			t.Errorf("body of %d bytes: read %d, want %d", tc.size, body.n, tc.wantRead)
		}
	}
}

func TestBodyTooLargeNotRetriedNorCounted(t *testing.T) {
	srv, hits := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			_, _ = w.Write(make([]byte, maxBody+1))
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	f := newFake()
	c := newClient(f, Options{MaxAttempts: 3, BreakerThreshold: 1})
	if _, err := c.Get(context.Background(), srv.URL); err == nil {
		t.Fatal("want error for body over 10 MiB")
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1 (no retry)", hits.Load())
	}
	wantSleeps(t, f)
	body, err := c.Get(context.Background(), srv.URL) // threshold 1: a counted failure would open the breaker
	if err != nil || string(body) != "ok" {
		t.Errorf("body = %q err = %v, want ok: too large must not count as a breaker failure", body, err)
	}
}

func TestUnsupportedSchemeFailsFast(t *testing.T) {
	srv, hits := serve(t, status(http.StatusOK))
	f := newFake()
	_, err := newClient(f, Options{MaxAttempts: 3}).Get(context.Background(), "ftp"+strings.TrimPrefix(srv.URL, "http"))
	if err == nil {
		t.Fatal("want error")
	}
	if hits.Load() != 0 {
		t.Errorf("hits = %d, want 0", hits.Load())
	}
	wantSleeps(t, f)
}

func TestCrossHostRedirectRefused(t *testing.T) {
	// https target on another host: only the host check can refuse it (scheme is fine).
	var bHits atomic.Int32
	b := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { bHits.Add(1) }))
	t.Cleanup(b.Close)
	a, aHits := serve(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, b.URL, http.StatusFound)
	})
	f := newFake()
	hc := b.Client() // trusts b's certificate, so without the host check the redirect would reach b
	hc.CheckRedirect = checkRedirect
	if _, err := newClient(f, Options{HTTPClient: hc, MaxAttempts: 3}).Get(context.Background(), a.URL); err == nil {
		t.Fatal("want error")
	}
	if bHits.Load() != 0 {
		t.Errorf("redirect target got %d requests, want 0", bHits.Load())
	}
	if aHits.Load() != 1 {
		t.Errorf("origin hits = %d, want 1 (no retry)", aHits.Load())
	}
	wantSleeps(t, f)
}

func TestErrorsDoNotLeakQuery(t *testing.T) {
	const secret = "SECRET"
	t.Run("connection refused", func(t *testing.T) {
		srv, _ := serve(t, status(http.StatusOK))
		srv.Close()
		_, err := newClient(newFake(), Options{MaxAttempts: 2}).Get(context.Background(), srv.URL+"/p?apikey="+secret)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("err = %v, want an error without the query", err)
		}
	})
	t.Run("status 500", func(t *testing.T) {
		srv, _ := serve(t, status(http.StatusInternalServerError))
		_, err := newClient(newFake(), Options{MaxAttempts: 2}).Get(context.Background(), srv.URL+"/p?apikey="+secret)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("err = %v, want an error without the query", err)
		}
	})
}

func TestBreakerHalfOpenBlocksConcurrentProbe(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	srv, hits := serve(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		switch n {
		case 1, 2:
			w.WriteHeader(http.StatusInternalServerError)
		case 3: // the probe: hold it in flight
			close(started)
			<-release
			_, _ = w.Write([]byte("ok"))
		default:
			_, _ = w.Write([]byte("ok"))
		}
	})
	t.Cleanup(unblock) // runs before srv.Close, even if the test fails midway
	f := newFake()
	c := newClient(f, Options{MaxAttempts: 1, BreakerThreshold: 2, BreakerCooldown: time.Minute})
	for range 2 {
		_, _ = c.Get(context.Background(), srv.URL)
	}
	f.now = f.now.Add(time.Minute) // cooldown elapsed: half-open
	done := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), srv.URL)
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("probe finished early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("probe never reached the server")
	}
	if _, err := c.Get(context.Background(), srv.URL); !errors.Is(err, ErrCircuitOpen) {
		t.Errorf("err = %v, want ErrCircuitOpen while the probe is in flight", err)
	}
	unblock()
	if err := <-done; err != nil {
		t.Errorf("probe err = %v", err)
	}
	if hits.Load() != 3 {
		t.Errorf("hits = %d, want 3 (second Get must not reach the server)", hits.Load())
	}
}

func TestCheckRedirect(t *testing.T) {
	req := func(u string) *http.Request {
		r, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	via := func(n int) []*http.Request {
		v := make([]*http.Request, n)
		for i := range v {
			v[i] = req("https://api.test/a")
		}
		return v
	}
	for _, tc := range []struct {
		name string
		to   string
		via  int
		ok   bool
	}{
		{"same host https", "https://api.test/b", 1, true},
		{"other host", "https://evil.test/b", 1, false},
		{"downgrade to http", "http://api.test/b", 1, false},
		{"last allowed redirect", "https://api.test/b", maxRedirects, true},
		{"too many redirects", "https://api.test/b", maxRedirects + 1, false},
	} {
		if err := checkRedirect(req(tc.to), via(tc.via)); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok = %v", tc.name, err, tc.ok)
		}
	}
}
