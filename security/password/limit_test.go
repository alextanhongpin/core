package password_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alextanhongpin/core/security/password"
	"github.com/alextanhongpin/core/sync/ratelimit"
	"github.com/alextanhongpin/core/sync/throttle"
)

// slowHasher blocks every call until release is closed.
type slowHasher struct {
	password.Hasher
	started chan struct{}
	release chan struct{}
}

func (h slowHasher) Verify(context.Context, string, string) error {
	h.started <- struct{}{}
	<-h.release
	return nil
}

func TestThrottle(t *testing.T) {
	slow := slowHasher{started: make(chan struct{}), release: make(chan struct{})}
	h := password.Throttle(slow, throttle.MustNew(throttle.Config{Limit: 1}))

	done := make(chan error)
	go func() { done <- h.Verify(t.Context(), "", "") }()
	<-slow.started

	wantErr(t, h.Verify(t.Context(), "", ""), throttle.ErrCapacityExceeded)
	_, err := h.Hash(t.Context(), "password")
	wantErr(t, err, throttle.ErrCapacityExceeded)

	close(slow.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

type accountKey struct{}

func withAccount(ctx context.Context, account string) context.Context {
	return context.WithValue(ctx, accountKey{}, account)
}

var errNoAccount = errors.New("no account")

func accountFrom(ctx context.Context) (string, error) {
	account, ok := ctx.Value(accountKey{}).(string)
	if !ok {
		return "", errNoAccount
	}
	return account, nil
}

func TestRateLimit(t *testing.T) {
	limiter := ratelimit.MustNewFixedWindow(ratelimit.Config{Limit: 2, Period: time.Hour})
	h := password.RateLimit(newHasher(t, cheap), limiter, accountFrom)
	alice, bob := withAccount(t.Context(), "alice"), withAccount(t.Context(), "bob")

	stored, err := h.Hash(alice, "password")
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.Verify(alice, stored, "guess"), password.ErrMismatch)

	// Even the right password is not checked now.
	wantErr(t, h.Verify(alice, stored, "password"), password.ErrRateLimited)
	_, err = h.Hash(alice, "password")
	wantErr(t, err, password.ErrRateLimited)

	if err := h.Verify(bob, stored, "password"); err != nil {
		t.Fatalf("another account is limited too: %v", err)
	}
	wantErr(t, h.Verify(t.Context(), stored, "password"), errNoAccount)
}

func TestDecoratorsCombine(t *testing.T) {
	inner := newHasher(t, cheap)
	h := password.RateLimit(
		password.Throttle(inner, throttle.MustNew(throttle.Config{Limit: 1})),
		ratelimit.MustNewGCRA(ratelimit.Config{Limit: 100, Period: time.Second, Burst: 100}),
		func(context.Context) (string, error) { return "key", nil },
	)
	stored, err := h.Hash(t.Context(), "password")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Verify(t.Context(), stored, "password"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.Verify(t.Context(), stored, "guess"), password.ErrMismatch)
	if h.NeedsRehash(stored) || !h.NeedsRehash("old") {
		t.Error("NeedsRehash is not passed through")
	}
}

func TestCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	h := newHasher(t, cheap)
	_, err := h.Hash(ctx, "password")
	wantErr(t, err, context.Canceled)
	wantErr(t, h.Verify(ctx, "", "password"), context.Canceled)
}
