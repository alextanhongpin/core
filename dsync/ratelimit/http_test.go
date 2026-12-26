package ratelimit_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/dsync/ratelimit"
	redis "github.com/redis/go-redis/v9"
)

var errRedis = errors.New("redis down")

// fakeLimiter answers Limit with fn and counts the calls.
type fakeLimiter struct {
	ratelimit.RateLimiter
	fn    func(ctx context.Context) (*ratelimit.Result, error)
	calls int
}

func (f *fakeLimiter) Limit(ctx context.Context, key string) (*ratelimit.Result, error) {
	f.calls++
	return f.fn(ctx)
}

func answer(res *ratelimit.Result, err error) *fakeLimiter {
	return &fakeLimiter{fn: func(context.Context) (*ratelimit.Result, error) { return res, err }}
}

func staticKey(key string) func(*http.Request) (string, error) {
	return func(*http.Request) (string, error) { return key, nil }
}

func okHandler(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

func get(ctx context.Context, h http.Handler) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
	return rec
}

func TestMiddlewareDecisions(t *testing.T) {
	allowed := &ratelimit.Result{Allow: true, Remaining: 4}
	denied := &ratelimit.Result{RetryAfter: 1200 * time.Millisecond}
	fallback := func(allow bool) func(string) (bool, time.Duration) {
		return func(string) (bool, time.Duration) { return allow, 0 }
	}
	tests := []struct {
		name       string
		cfg        ratelimit.MiddlewareConfig
		status     int
		retryAfter string
		remaining  string
		want       ratelimit.Decision
	}{
		{"allowed", ratelimit.MiddlewareConfig{Limiter: answer(allowed, nil), OnFailure: ratelimit.FailClosed},
			200, "", "4", ratelimit.Decision{Key: "k", Allow: true}},
		{"denied rounds up", ratelimit.MiddlewareConfig{Limiter: answer(denied, nil), OnFailure: ratelimit.FailOpen},
			429, "2", "0", ratelimit.Decision{Key: "k"}},
		{"fail open", ratelimit.MiddlewareConfig{Limiter: answer(nil, errRedis), OnFailure: ratelimit.FailOpen},
			200, "", "", ratelimit.Decision{Key: "k", Allow: true, Fallback: true, Err: errRedis}},
		{"fail closed", ratelimit.MiddlewareConfig{Limiter: answer(nil, errRedis), OnFailure: ratelimit.FailClosed},
			503, "", "", ratelimit.Decision{Key: "k", Fallback: true, Err: errRedis}},
		{"fail local allowed", ratelimit.MiddlewareConfig{Limiter: answer(nil, errRedis), OnFailure: ratelimit.FailLocal, Fallback: fallback(true)},
			200, "", "", ratelimit.Decision{Key: "k", Allow: true, Fallback: true, Err: errRedis}},
		{"fail local denied", ratelimit.MiddlewareConfig{Limiter: answer(nil, errRedis), OnFailure: ratelimit.FailLocal, Fallback: fallback(false)},
			429, "1", "", ratelimit.Decision{Key: "k", Fallback: true, Err: errRedis}},
		{"empty key", ratelimit.MiddlewareConfig{Limiter: answer(allowed, nil), OnFailure: ratelimit.FailOpen, KeyFunc: staticKey("")},
			500, "", "", ratelimit.Decision{Err: ratelimit.ErrEmptyKey}},
		{"dry run denied", ratelimit.MiddlewareConfig{Limiter: answer(denied, nil), OnFailure: ratelimit.FailOpen, DryRun: true},
			200, "", "", ratelimit.Decision{Key: "k"}},
		{"dry run fail closed", ratelimit.MiddlewareConfig{Limiter: answer(nil, errRedis), OnFailure: ratelimit.FailClosed, DryRun: true},
			200, "", "", ratelimit.Decision{Key: "k", Fallback: true, Err: errRedis}},
		{"dry run empty key", ratelimit.MiddlewareConfig{Limiter: answer(allowed, nil), OnFailure: ratelimit.FailOpen, KeyFunc: staticKey(""), DryRun: true},
			200, "", "", ratelimit.Decision{Err: ratelimit.ErrEmptyKey}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []ratelimit.Decision
			if tt.cfg.KeyFunc == nil {
				tt.cfg.KeyFunc = staticKey("k")
			}
			tt.cfg.Observe = func(_ context.Context, d ratelimit.Decision) {
				d.Duration = 0
				got = append(got, d)
			}
			served := false
			h := ratelimit.MustNewMiddleware(tt.cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				served = true
			}))
			rec := get(t.Context(), h)
			if rec.Code != tt.status || served != (tt.status == 200) {
				t.Errorf("status = %d, served = %t, want status %d", rec.Code, served, tt.status)
			}
			if v := rec.Header().Get("Retry-After"); v != tt.retryAfter {
				t.Errorf("Retry-After = %q, want %q", v, tt.retryAfter)
			}
			if v := rec.Header().Get("X-RateLimit-Remaining"); v != tt.remaining {
				t.Errorf("X-RateLimit-Remaining = %q, want %q", v, tt.remaining)
			}
			if len(got) != 1 || got[0] != tt.want {
				t.Errorf("decisions = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMiddlewareCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		down := true
		// A slow Redis: it blocks until the middleware's timeout.
		limiter := &fakeLimiter{fn: func(ctx context.Context) (*ratelimit.Result, error) {
			if down {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return &ratelimit.Result{Allow: true}, nil
		}}
		var last ratelimit.Decision
		h := ratelimit.MustNewMiddleware(ratelimit.MiddlewareConfig{
			Limiter: limiter, KeyFunc: staticKey("k"), OnFailure: ratelimit.FailOpen,
			Timeout: 10 * time.Millisecond, Cooldown: time.Second,
			Observe: func(_ context.Context, d ratelimit.Decision) { last = d },
		})(http.HandlerFunc(okHandler))
		send := func(n, wantCalls int) {
			t.Helper()
			for range n {
				if rec := get(t.Context(), h); rec.Code != 200 {
					t.Fatalf("status = %d", rec.Code)
				}
			}
			if limiter.calls != wantCalls {
				t.Fatalf("limiter calls = %d, want %d", limiter.calls, wantCalls)
			}
		}

		start := time.Now()
		send(5, 5)
		if took := time.Since(start); took != 50*time.Millisecond {
			t.Fatalf("5 calls took %s, want 5 timeouts", took)
		}
		send(10, 5) // Skipped.
		if !errors.Is(last.Err, ratelimit.ErrCoolingDown) || last.Duration != 0 {
			t.Fatalf("last decision = %+v", last)
		}
		time.Sleep(time.Second)
		send(10, 6) // One failed probe.
		time.Sleep(time.Second)
		down = false
		send(10, 16) // The probe succeeds and calls resume.
	})
}

func TestMiddlewareClientCanceled(t *testing.T) {
	limiter := &fakeLimiter{fn: func(ctx context.Context) (*ratelimit.Result, error) { return nil, ctx.Err() }}
	h := ratelimit.MustNewMiddleware(ratelimit.MiddlewareConfig{
		Limiter: limiter, KeyFunc: staticKey("k"), OnFailure: ratelimit.FailOpen,
		Observe: func(_ context.Context, d ratelimit.Decision) { t.Errorf("unexpected decision %+v", d) },
	})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("served a canceled request") }))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range 10 {
		get(ctx, h)
	}
	if limiter.calls != 10 {
		t.Fatalf("limiter calls = %d: canceled clients started a cooldown", limiter.calls)
	}
}

func TestMiddlewareConfig(t *testing.T) {
	valid := ratelimit.MiddlewareConfig{Limiter: answer(nil, nil), KeyFunc: staticKey("k"), OnFailure: ratelimit.FailOpen}
	if _, err := ratelimit.NewMiddleware(valid); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*ratelimit.MiddlewareConfig){
		"no limiter":     func(c *ratelimit.MiddlewareConfig) { c.Limiter = nil },
		"no key func":    func(c *ratelimit.MiddlewareConfig) { c.KeyFunc = nil },
		"no policy":      func(c *ratelimit.MiddlewareConfig) { c.OnFailure = 0 },
		"unknown policy": func(c *ratelimit.MiddlewareConfig) { c.OnFailure = 99 },
		"local, no func": func(c *ratelimit.MiddlewareConfig) { c.OnFailure = ratelimit.FailLocal },
		"unused fallback": func(c *ratelimit.MiddlewareConfig) {
			c.Fallback = func(string) (bool, time.Duration) { return true, 0 }
		},
		"negative timeout":  func(c *ratelimit.MiddlewareConfig) { c.Timeout = -1 },
		"negative cooldown": func(c *ratelimit.MiddlewareConfig) { c.Cooldown = -1 },
	} {
		cfg := valid
		change(&cfg)
		if _, err := ratelimit.NewMiddleware(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Two middlewares stand in for two replicas sharing one quota.
func TestMiddlewareSharesQuotaInRedis(t *testing.T) {
	client := newClient(t)
	replica := func() http.Handler {
		return ratelimit.MustNewMiddleware(ratelimit.MiddlewareConfig{
			Limiter:   ratelimit.MustNewFixedWindow(client, ratelimit.Config{Limit: 2, Period: time.Minute}),
			KeyFunc:   staticKey(t.Name()),
			OnFailure: ratelimit.FailClosed,
			Timeout:   5 * time.Second,
		})(http.HandlerFunc(okHandler))
	}
	a, b := replica(), replica()
	for i, want := range []int{200, 200, 429, 429} {
		h := a
		if i%2 == 1 {
			h = b
		}
		if rec := get(t.Context(), h); rec.Code != want {
			t.Errorf("request %d: status = %d, want %d", i+1, rec.Code, want)
		}
	}
}

func TestMiddlewareRedisUnreachable(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", ContextTimeoutEnabled: true})
	defer client.Close()
	h := ratelimit.MustNewMiddleware(ratelimit.MiddlewareConfig{
		Limiter:   ratelimit.MustNewGCRA(client, ratelimit.Config{}),
		KeyFunc:   staticKey("k"),
		OnFailure: ratelimit.FailClosed,
	})(http.HandlerFunc(okHandler))
	if rec := get(t.Context(), h); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}
