package ratelimit

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

type fun[K, V any] func(context.Context, K) (V, error)

type FuncConfig[T any] struct {
	RateLimiter ratelimiter
	KeyFn       func(context.Context, T) (string, error)
}

func Func[K, V any](fn fun[K, V], cfg FuncConfig[K]) fun[K, V] {
	return func(ctx context.Context, req K) (V, error) {
		var zero V
		key, err := cfg.KeyFn(ctx, req)
		if err != nil {
			return zero, err
		}
		if !cfg.RateLimiter.Allow(key) {
			return zero, ErrTooManyRequests
		}

		return fn(ctx, req)
	}
}

// HTTP limits requests by the key that cfg.KeyFn returns and answers 429 when
// the limit is reached. If KeyFn fails, the error is logged with slog and the
// client gets a 500 without its text.
func HTTP(next http.Handler, cfg FuncConfig[*http.Request]) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, err := cfg.KeyFn(r.Context(), r)
		if err != nil {
			slog.ErrorContext(r.Context(), "ratelimit: key function failed", "error", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		res := cfg.RateLimiter.Limit(key)
		if !res.Allow {
			seconds := int64(res.RetryAfter / time.Second)
			if res.RetryAfter%time.Second != 0 {
				seconds++
			}
			w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}

		w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", res.Limit))
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", res.Remaining))
		w.Header().Set("X-RateLimit-Reset", res.ResetAfter.String())
		next.ServeHTTP(w, r)
	})
}
