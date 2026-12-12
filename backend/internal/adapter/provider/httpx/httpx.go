// Package httpx is a GET client for public quote APIs with anti-block
// measures: per-host rate limit, retries with exponential backoff and jitter,
// Retry-After support and a per-host circuit breaker.
package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	userAgent    = "oh-my-wallet/0.1" // generic on purpose: no personal data
	maxBody      = 10 << 20
	maxErrDrain  = 4 << 10 // bytes of a non-2xx body read before closing it
	maxRedirects = 10      // redirects followed per request; the 11th is refused
)

// ErrCircuitOpen is returned, without touching the network, while the host's breaker is open.
var ErrCircuitOpen = errors.New("circuit breaker open")

// Permanent errors: retrying cannot help.
var (
	errTooLarge = errors.New("response body too large")
	errRedirect = errors.New("redirect refused")
)

// StatusError is returned for a non-2xx response.
type StatusError struct {
	Code       int
	RetryAfter time.Duration // parsed Retry-After of a 429/503; 0 if absent or invalid
}

func (e *StatusError) Error() string { return fmt.Sprintf("unexpected HTTP status %d", e.Code) }

// Options configures a Client. Zero values (nil funcs, 0 durations/ints) get defaults.
type Options struct {
	// HTTPClient default: follows only same-host https redirects (max 10). A custom
	// client is used as is: it keeps its own redirect policy (Go's default if unset), not checkRedirect.
	HTTPClient       *http.Client
	Timeout          time.Duration // per attempt; default 10s
	MaxAttempts      int           // default 3
	BaseBackoff      time.Duration // default 500ms
	MaxBackoff       time.Duration // caps backoff and Retry-After; default 30s
	MinInterval      time.Duration // min gap between requests to the same host; default 1s, negative disables
	BreakerThreshold int           // consecutive failures that open the breaker; default 5
	BreakerCooldown  time.Duration // default 1m
	Now              func() time.Time
	Sleep            func(ctx context.Context, d time.Duration) error
	Jitter           func(d time.Duration) time.Duration // default full jitter: random in [0, d)
}

// Client is safe for concurrent use.
type Client struct {
	o     Options
	mu    sync.Mutex
	hosts map[string]*hostState
}

type hostState struct {
	last      time.Time // last reserved request slot, for the rate limit
	fails     int       // consecutive failures
	openUntil time.Time // breaker rejects until then
}

func New(opts Options) *Client {
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{CheckRedirect: checkRedirect}
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 3
	}
	if opts.BaseBackoff <= 0 {
		opts.BaseBackoff = 500 * time.Millisecond
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = 30 * time.Second
	}
	if opts.MinInterval == 0 {
		opts.MinInterval = time.Second
	}
	if opts.BreakerThreshold <= 0 {
		opts.BreakerThreshold = 5
	}
	if opts.BreakerCooldown <= 0 {
		opts.BreakerCooldown = time.Minute
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Sleep == nil {
		opts.Sleep = sleep
	}
	if opts.Jitter == nil {
		opts.Jitter = fullJitter
	}
	return &Client{o: opts, hosts: map[string]*hostState{}}
}

// Get returns the body of a 2xx response. It retries network errors, 5xx and
// 429; other statuses fail at once with a *StatusError. 401 and 403 are not
// retried but count as breaker failures (likely a WAF or ban); other 4xx do not.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid URL") // never echo it: may carry API keys
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("unsupported URL scheme")
	}
	host := u.Host
	var last error // previous attempt's error, kept for a breaker rejection
	for attempt := 0; ; attempt++ {
		if err := c.throttle(ctx, host); err != nil {
			return nil, err
		}
		if !c.admit(host) { // after the wait: the breaker may have opened while we slept
			return nil, openErr(host, last)
		}
		body, err := c.fetch(ctx, rawURL)
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		opened := !permanent(err) && c.record(host, !hostFailed(err)) // permanent errors say nothing about the host
		if err == nil {
			return body, nil
		}
		if !retryable(err) || attempt+1 >= c.o.MaxAttempts {
			return nil, fmt.Errorf("%s: %w", host, err)
		}
		if opened { // this failure opened the breaker: don't sleep for nothing
			return nil, openErr(host, err)
		}
		last = err
		if err := c.o.Sleep(ctx, c.backoff(attempt, err)); err != nil {
			return nil, err
		}
	}
}

func (c *Client) fetch(ctx context.Context, rawURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.o.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.o.HTTPClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // url.Error embeds the full URL, which may carry API keys
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrDrain)) // lets the connection be reused
		se := &StatusError{Code: resp.StatusCode}
		if se.Code == http.StatusTooManyRequests || se.Code == http.StatusServiceUnavailable {
			se.RetryAfter = c.parseRetryAfter(resp.Header.Get("Retry-After"))
		}
		return nil, se
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, errTooLarge
	}
	return body, nil
}

// checkRedirect follows only same-host https redirects: a quote API has no
// reason to send us elsewhere, and a redirect must not carry us off-host.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host || len(via) > maxRedirects {
		return errRedirect
	}
	return nil
}

func permanent(err error) bool { return errors.Is(err, errTooLarge) || errors.Is(err, errRedirect) }

// retryable: network errors, 429 and 5xx. Not success, other 4xx, or a permanent error.
func retryable(err error) bool {
	if err == nil || permanent(err) {
		return false
	}
	var se *StatusError
	if errors.As(err, &se) {
		return se.Code == http.StatusTooManyRequests || se.Code >= 500
	}
	return true
}

// hostFailed: what the breaker counts as a failure. The retryable errors plus
// 401/403, which retrying cannot fix. Other 4xx mean the host answered.
func hostFailed(err error) bool {
	var se *StatusError
	if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
		return true
	}
	return retryable(err)
}

// backoff is the wait before retry number attempt+1: Retry-After if the server
// sent one, else BaseBackoff*2^attempt with jitter; both capped at MaxBackoff.
func (c *Client) backoff(attempt int, err error) time.Duration {
	var se *StatusError
	if errors.As(err, &se) && se.RetryAfter > 0 {
		return min(se.RetryAfter, c.o.MaxBackoff)
	}
	d := c.o.BaseBackoff
	for i := 0; i < attempt && d < c.o.MaxBackoff; i++ {
		d *= 2
	}
	return c.o.Jitter(min(d, c.o.MaxBackoff))
}

// parseRetryAfter accepts delta-seconds or an HTTP date; 0 if invalid, negative or past.
func (c *Client) parseRetryAfter(v string) time.Duration {
	// Atoi returns the max-magnitude int (signed) on ErrRange, so huge values clamp like any other.
	if s, err := strconv.Atoi(v); err == nil || errors.Is(err, strconv.ErrRange) {
		return time.Duration(max(0, min(s, 86400))) * time.Second // clamp avoids overflow; MaxBackoff caps later
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, t.Sub(c.o.Now()))
	}
	return 0
}

// admit is the breaker gate, called once per attempt right before the fetch. After
// the cooldown it lets one probe through (half-open) by leasing the host for
// BreakerCooldown, so others are rejected until record replaces the lease or it
// expires; a probe that records nothing (cancelled, too large, redirect refused)
// leaves the lease for a full cooldown. Reports whether the request may go.
func (c *Client) admit(host string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.host(host)
	if h.fails < c.o.BreakerThreshold {
		return true
	}
	now := c.o.Now()
	if now.Before(h.openUntil) {
		return false
	}
	h.openUntil = now.Add(c.o.BreakerCooldown)
	return true
}

func openErr(host string, last error) error {
	if last == nil {
		return fmt.Errorf("%w: %s", ErrCircuitOpen, host)
	}
	return fmt.Errorf("%w: %s; last error: %w", ErrCircuitOpen, host, last)
}

// record updates the breaker: success closes it, a failure at or over the
// threshold (re)opens it for BreakerCooldown. Reports whether it is now open.
func (c *Client) record(host string, ok bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.host(host)
	if ok {
		h.fails = 0
		return false
	}
	h.fails++
	if h.fails < c.o.BreakerThreshold {
		return false
	}
	h.openUntil = c.o.Now().Add(c.o.BreakerCooldown)
	return true
}

// throttle reserves the next request slot for the host and waits for it.
func (c *Client) throttle(ctx context.Context, host string) error {
	c.mu.Lock()
	h := c.host(host)
	now := c.o.Now()
	at := now
	if next := h.last.Add(c.o.MinInterval); next.After(at) {
		at = next
	}
	h.last = at
	c.mu.Unlock()
	if d := at.Sub(now); d > 0 {
		return c.o.Sleep(ctx, d)
	}
	return nil
}

// host must be called with c.mu held.
func (c *Client) host(name string) *hostState {
	h, ok := c.hosts[name]
	if !ok {
		h = &hostState{}
		c.hosts[name] = h
	}
	return h
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func fullJitter(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return rand.N(d)
}
