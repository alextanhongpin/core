package idempotent_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/alextanhongpin/core/dsync/idempotent"
)

var errNetwork = errors.New("network error")

type memEntry struct {
	value     string
	expiresAt time.Time
}

// memStore is an in-memory Store. The hooks inject faults; they run without
// the mutex held.
type memStore struct {
	mu   sync.Mutex
	data map[string]memEntry

	// beforeSwap runs before each CompareAndSwap; an error fails the call
	// without applying it.
	beforeSwap func(ctx context.Context, renewal bool) error
	// afterSwap can replace the result of an applied CompareAndSwap.
	afterSwap func(renewal bool) error
	// acquireReplyLost makes LoadOrStore behave like a client that resends SET
	// NX GET after losing the reply: it finds its own value.
	acquireReplyLost bool
}

func newMemStore() *memStore { return &memStore{data: make(map[string]memEntry)} }

func (s *memStore) get(key string) (string, bool) {
	e, ok := s.data[key]
	if !ok || !time.Now().Before(e.expiresAt) {
		return "", false
	}
	return e.value, true
}

func (s *memStore) LoadOrStore(_ context.Context, key, value string, ttl time.Duration) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if curr, ok := s.get(key); ok {
		return curr, true, nil
	}
	s.data[key] = memEntry{value, time.Now().Add(ttl)}
	return value, s.acquireReplyLost, nil
}

func (s *memStore) CompareAndSwap(ctx context.Context, key, oldValue, newValue string, ttl time.Duration) error {
	renewal := oldValue == newValue
	if s.beforeSwap != nil {
		if err := s.beforeSwap(ctx, renewal); err != nil {
			return err
		}
	}
	s.mu.Lock()
	curr, ok := s.get(key)
	if !ok || curr != oldValue {
		s.mu.Unlock()
		return idempotent.ErrLockConflict
	}
	s.data[key] = memEntry{newValue, time.Now().Add(ttl)}
	s.mu.Unlock()
	if s.afterSwap != nil {
		return s.afterSwap(renewal)
	}
	return nil
}

func (s *memStore) CompareAndDelete(_ context.Context, key, oldValue string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if curr, ok := s.get(key); !ok || curr != oldValue {
		return idempotent.ErrLockConflict
	}
	delete(s.data, key)
	return nil
}

// Regression: a single failed renewal or commit, or a lost reply, discarded a
// successful result, so the next retry ran the side effect again.
func TestSuccessSurvivesStoreFaults(t *testing.T) {
	// failOnce returns err on the first renewal (or the first commit).
	failOnce := func(onRenewal bool, err error) func(bool) error {
		var failed atomic.Bool
		return func(renewal bool) error {
			if renewal == onRenewal && failed.CompareAndSwap(false, true) {
				return err
			}
			return nil
		}
	}
	before := func(f func(bool) error) func(context.Context, bool) error {
		return func(_ context.Context, renewal bool) error { return f(renewal) }
	}

	tests := map[string]func(*memStore){
		"renewal fails once":   func(s *memStore) { s.beforeSwap = before(failOnce(true, errNetwork)) },
		"commit fails once":    func(s *memStore) { s.beforeSwap = before(failOnce(false, errNetwork)) },
		"commit reply lost":    func(s *memStore) { s.afterSwap = failOnce(false, errNetwork) },
		"commit resent":        func(s *memStore) { s.afterSwap = failOnce(false, idempotent.ErrLockConflict) },
		"acquire reply resent": func(s *memStore) { s.acquireReplyLost = true },
	}
	for name, inject := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := newMemStore()
				inject(store)
				executions := 0
				h := idempotent.MustNew(store).MustHandlerFunc(func(ctx context.Context, _ string) (string, error) {
					executions++
					select {
					case <-ctx.Done():
						return "", context.Cause(ctx)
					case <-time.After(15 * time.Second): // longer than LockTTL
						return "charged", nil
					}
				}, idempotent.HandlerConfig{})

				is := assert.New(t)
				res, shared, err := h.Do(t.Context(), "k", "req")
				is.NoError(err)
				is.False(shared)
				is.Equal("charged", res)

				res, shared, err = h.Do(t.Context(), "k", "req")
				is.NoError(err)
				is.True(shared)
				is.Equal("charged", res)
				is.Equal(1, executions)
			})
		})
	}
}

// Regression: a hung renewal kept the task running past the end of its lease,
// while another process could already own the key.
func TestHungRenewalCancelsTaskWhenLeaseExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newMemStore()
		// Ignores its context, like go-redis without ContextTimeoutEnabled.
		store.beforeSwap = func(context.Context, bool) error {
			time.Sleep(time.Minute)
			return errNetwork
		}
		start := time.Now()
		var canceledAfter time.Duration
		h := idempotent.MustNew(store).MustHandlerFunc(func(ctx context.Context, _ string) (string, error) {
			<-ctx.Done()
			canceledAfter = time.Since(start)
			return "", ctx.Err()
		}, idempotent.HandlerConfig{LockTTL: 10 * time.Second})

		_, _, err := h.Do(t.Context(), "k", "req")
		assert.ErrorIs(t, err, idempotent.ErrLockConflict)
		assert.Equal(t, 10*time.Second, canceledAfter)
	})
}

// If the result cannot be stored at all, the key must stay blocked until the
// lease expires: the commit may have been applied, and an immediate retry would
// repeat the side effect.
func TestFailedCommitKeepsKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newMemStore()
		store.beforeSwap = func(context.Context, bool) error { return errNetwork }
		executions := 0
		h := idempotent.MustNew(store).MustHandlerFunc(func(context.Context, string) (string, error) {
			executions++
			return "charged", nil
		}, idempotent.HandlerConfig{LockTTL: 10 * time.Second})

		_, _, err := h.Do(t.Context(), "k", "req")
		assert.ErrorIs(t, err, errNetwork)
		_, _, err = h.Do(t.Context(), "k", "req")
		assert.ErrorIs(t, err, idempotent.ErrRequestInFlight)
		assert.Equal(t, 1, executions)
	})
}
