package password

import (
	"context"
	"errors"
	"fmt"
)

// ErrRateLimited is returned by a RateLimit hasher when there were too many
// attempts. The password was not checked.
var ErrRateLimited = errors.New("password: too many attempts")

// Throttler runs fn when there is room, or returns an error without running it.
// *throttle.Throttler from core/sync/throttle implements it.
type Throttler interface {
	Do(ctx context.Context, fn func(context.Context) error) error
}

// Throttle returns a Hasher that calls next only when t admits the call. Every
// hash uses a lot of memory and CPU, so this keeps a burst of logins from
// exhausting the server. When t refuses, its error is returned unchanged.
func Throttle(next Hasher, t Throttler) Hasher {
	return throttled{Hasher: next, throttler: t}
}

type throttled struct {
	Hasher
	throttler Throttler
}

func (h throttled) Hash(ctx context.Context, password string) (stored string, err error) {
	err = h.throttler.Do(ctx, func(ctx context.Context) error {
		var err error
		stored, err = h.Hasher.Hash(ctx, password)
		return err
	})

	return stored, err
}

func (h throttled) Verify(ctx context.Context, stored, password string) error {
	return h.throttler.Do(ctx, func(ctx context.Context) error {
		return h.Hasher.Verify(ctx, stored, password)
	})
}

// RateLimiter reports whether key may make another attempt, and counts it.
// *ratelimit.GCRA and *ratelimit.FixedWindow from core/sync/ratelimit implement
// it.
type RateLimiter interface {
	Allow(key string) bool
}

// RateLimit returns a Hasher that allows each key a limited number of Hash and
// Verify calls, and returns ErrRateLimited beyond that. It slows down password
// guessing.
//
// key says whom to limit, such as the account and client IP that the caller
// put in the context. If it fails, the call is refused with its error.
func RateLimit(next Hasher, l RateLimiter, key func(context.Context) (string, error)) Hasher {
	return rateLimited{Hasher: next, limiter: l, key: key}
}

type rateLimited struct {
	Hasher
	limiter RateLimiter
	key     func(context.Context) (string, error)
}

func (h rateLimited) allow(ctx context.Context) error {
	key, err := h.key(ctx)
	if err != nil {
		return fmt.Errorf("password: rate limit key: %w", err)
	}
	if !h.limiter.Allow(key) {
		return ErrRateLimited
	}

	return nil
}

func (h rateLimited) Hash(ctx context.Context, password string) (string, error) {
	if err := h.allow(ctx); err != nil {
		return "", err
	}

	return h.Hasher.Hash(ctx, password)
}

func (h rateLimited) Verify(ctx context.Context, stored, password string) error {
	if err := h.allow(ctx); err != nil {
		return err
	}

	return h.Hasher.Verify(ctx, stored, password)
}
