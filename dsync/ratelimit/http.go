package ratelimit

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// ErrCoolingDown is reported in Decision.Err when Redis was not asked because
// it failed repeatedly just before.
var ErrCoolingDown = errors.New("ratelimit: Redis skipped after repeated failures")

// cooldownAfter is the number of consecutive failures that starts a cooldown.
const cooldownAfter = 5

// FailurePolicy decides what the middleware does with a request when Redis
// cannot answer. There is no default, because the right choice depends on what
// the limit protects.
type FailurePolicy int

const (
	// FailOpen lets the request through without a limit.
	FailOpen FailurePolicy = iota + 1

	// FailClosed rejects the request with 503 Service Unavailable.
	FailClosed

	// FailLocal asks MiddlewareConfig.Fallback instead.
	FailLocal
)

// MiddlewareConfig configures NewMiddleware. Limiter, KeyFunc and OnFailure
// are required.
type MiddlewareConfig struct {
	// Limiter makes the decision, normally a *GCRA or *FixedWindow.
	Limiter RateLimiter

	// KeyFunc returns the key to limit, including your own prefix. If it
	// returns an error or an empty key, the request is rejected with a 500, so
	// that a missing key can never bypass the limit.
	KeyFunc func(*http.Request) (string, error)

	// OnFailure decides what happens when Redis cannot answer.
	OnFailure FailurePolicy

	// Fallback decides in place of Redis. It is required with FailLocal and
	// must be nil otherwise. It must be safe for concurrent use. Give it about
	// the shared limit divided by the number of replicas.
	Fallback func(key string) (allow bool, retryAfter time.Duration)

	// Timeout bounds each Limiter call. Default 50ms. go-redis only honors it
	// while waiting for a reply if redis.Options.ContextTimeoutEnabled is set;
	// otherwise the client's ReadTimeout applies.
	Timeout time.Duration

	// Cooldown is how long Redis is skipped, and OnFailure applied directly,
	// after 5 consecutive failures. One request then tries Redis again.
	// Default 1s.
	Cooldown time.Duration

	// DryRun makes decisions and reports them to Observe, but never rejects a
	// request or sets a header. Quota is still consumed.
	DryRun bool

	// Observe, if set, is called synchronously with every decision, for
	// metrics and logs. It must be safe for concurrent use.
	Observe func(context.Context, Decision)
}

// Decision describes what the middleware decided for one request.
type Decision struct {
	// Key is the key returned by KeyFunc. It may identify a user, so think
	// before logging it, and do not use it as a metric label.
	Key string

	// Allow is the verdict. With DryRun a request goes through even if false.
	Allow bool

	// Fallback is true if OnFailure decided because Redis could not.
	Fallback bool

	// Err is why Redis could not decide, or why there was no usable key.
	Err error

	// Duration is how long the Limiter call took, zero if it was skipped.
	Duration time.Duration
}

func (c MiddlewareConfig) withDefaults() MiddlewareConfig {
	if c.Timeout == 0 {
		c.Timeout = 50 * time.Millisecond
	}
	if c.Cooldown == 0 {
		c.Cooldown = time.Second
	}
	return c
}

func (c MiddlewareConfig) validate() error {
	if c.Limiter == nil {
		return errors.New("ratelimit: middleware needs a Limiter")
	}
	if c.KeyFunc == nil {
		return errors.New("ratelimit: middleware needs a KeyFunc")
	}
	if c.OnFailure < FailOpen || c.OnFailure > FailLocal {
		return errors.New("ratelimit: OnFailure must be FailOpen, FailClosed or FailLocal")
	}
	if (c.OnFailure == FailLocal) != (c.Fallback != nil) {
		return errors.New("ratelimit: Fallback must be set with FailLocal, and only then")
	}
	if c.Timeout < 0 || c.Cooldown < 0 {
		return errors.New("ratelimit: Timeout and Cooldown cannot be negative")
	}
	return nil
}

// NewMiddleware returns HTTP middleware that limits requests by key.
//
//   - Denied requests get 429 Too Many Requests with a Retry-After header in
//     whole seconds, rounded up.
//   - Requests decided by Redis get an X-RateLimit-Remaining header.
//   - When Redis fails, is too slow or was not set up, OnFailure applies.
//
// Handlers wrapped by the same returned function share one cooldown.
func NewMiddleware(cfg MiddlewareConfig) (func(http.Handler) http.Handler, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	m := &middleware{cfg: cfg, cooldown: cooldown{period: cfg.Cooldown}}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m.serve(w, r, next)
		})
	}, nil
}

// MustNewMiddleware is like NewMiddleware but panics on error. Use it for
// startup configuration that is known to be valid.
func MustNewMiddleware(cfg MiddlewareConfig) func(http.Handler) http.Handler {
	mw, err := NewMiddleware(cfg)
	if err != nil {
		panic(err)
	}
	return mw
}

type middleware struct {
	cfg      MiddlewareConfig
	cooldown cooldown
}

func (m *middleware) serve(w http.ResponseWriter, r *http.Request, next http.Handler) {
	ctx := r.Context()
	key, err := m.cfg.KeyFunc(r)
	if err == nil && key == "" {
		err = ErrEmptyKey
	}
	if err != nil {
		m.observe(ctx, Decision{Key: key, Err: err})
		m.reject(w, r, next, http.StatusInternalServerError, 0)
		return
	}

	res, took, err := m.limit(ctx, key)
	if err == nil {
		m.observe(ctx, Decision{Key: key, Allow: res.Allow, Duration: took})
		if !m.cfg.DryRun {
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))
		}
		if !res.Allow {
			m.reject(w, r, next, http.StatusTooManyRequests, res.RetryAfter)
			return
		}
		next.ServeHTTP(w, r)
		return
	}
	if ctx.Err() != nil {
		// The client is gone. That is neither a Redis failure nor a decision.
		m.reject(w, r, next, http.StatusServiceUnavailable, 0)
		return
	}

	allow, status, retryAfter := m.cfg.OnFailure == FailOpen, http.StatusServiceUnavailable, time.Duration(0)
	if m.cfg.OnFailure == FailLocal {
		status = http.StatusTooManyRequests
		allow, retryAfter = m.cfg.Fallback(key)
	}
	m.observe(ctx, Decision{Key: key, Allow: allow, Fallback: true, Err: err, Duration: took})
	if !allow {
		m.reject(w, r, next, status, retryAfter)
		return
	}
	next.ServeHTTP(w, r)
}

// limit asks the Limiter, unless Redis is cooling down.
func (m *middleware) limit(ctx context.Context, key string) (*Result, time.Duration, error) {
	if !m.cooldown.ready() {
		return nil, 0, ErrCoolingDown
	}
	limitCtx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
	defer cancel()
	start := time.Now()
	res, err := m.cfg.Limiter.Limit(limitCtx, key)
	took := time.Since(start)
	if err == nil || ctx.Err() == nil {
		m.cooldown.record(err)
	}
	return res, took, err
}

func (m *middleware) observe(ctx context.Context, d Decision) {
	if m.cfg.Observe != nil {
		m.cfg.Observe(ctx, d)
	}
}

// reject answers with status, or calls next in a dry run.
func (m *middleware) reject(w http.ResponseWriter, r *http.Request, next http.Handler, status int, retryAfter time.Duration) {
	if m.cfg.DryRun {
		next.ServeHTTP(w, r)
		return
	}
	if status == http.StatusTooManyRequests {
		// Round up so that clients do not retry early.
		seconds := max(int64((retryAfter+time.Second-1)/time.Second), 1)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
	}
	http.Error(w, http.StatusText(status), status)
}

// cooldown stops calls for a period after repeated failures, so that requests
// do not all wait for the timeout while Redis is down.
type cooldown struct {
	period time.Duration

	mu       sync.Mutex
	failures int // consecutive
	until    time.Time
}

func (c *cooldown) ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failures < cooldownAfter {
		return true
	}
	now := time.Now()
	if now.Before(c.until) {
		return false
	}
	// Let this caller probe, and keep the others out until it reports back.
	c.until = now.Add(c.period)
	return true
}

func (c *cooldown) record(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.failures = 0
		return
	}
	c.failures++
	c.until = time.Now().Add(c.period)
}
