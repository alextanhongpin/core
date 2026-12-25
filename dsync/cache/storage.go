package cache

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"time"

	"golang.org/x/sync/singleflight"
)

// Storage is the set of operations every backend in this package implements
// ([Redis] and [FS] for raw bytes, [Cache] for typed values).
//
// TTL conventions are the same for all backends:
//   - ttl > 0 expires the key after ttl.
//   - ttl <= 0 stores the key without expiry (it lives until deleted).
//
// "Compare" operations (CompareAndSwap, CompareAndDelete) return [ErrNotExist]
// both when the key is missing and when its value does not match old.
//
// Atomicity and persistence guarantees depend on the backend. Implementations
// are safe for concurrent use.
type Storage[T any] interface {
	io.Closer

	// CompareAndDelete deletes key only if its current value equals old.
	// It returns ErrNotExist if the key is missing or the value differs.
	CompareAndDelete(ctx context.Context, key string, old T) error

	// CompareAndSwap replaces key's value with value only if the current value
	// equals old. It returns ErrNotExist if the key is missing or the value
	// differs.
	CompareAndSwap(ctx context.Context, key string, old, value T, ttl time.Duration) error

	// Load returns the value for key, or ErrNotExist.
	Load(ctx context.Context, key string) (T, error)

	// LoadAndDelete atomically returns and deletes key's value, or returns
	// ErrNotExist.
	LoadAndDelete(ctx context.Context, key string) (value T, err error)

	// LoadOrStore returns the existing value (loaded=true) or stores value and
	// returns it (loaded=false).
	LoadOrStore(ctx context.Context, key string, value T, ttl time.Duration) (curr T, loaded bool, err error)

	// LoadOrCreate returns the existing value (loaded=true). On a miss it calls
	// fn once per key within this process, stores the result with the TTL fn
	// returns, and returns it (loaded=false). Concurrent callers for the same
	// key wait for the first caller and share its result and error.
	//
	// fn's context keeps the first caller's values but not its cancellation. If
	// that caller gives up, it returns at once while fn gets 30 more seconds to
	// finish and store the result. So fn may outlive the call: it must not use
	// anything that ends with the request. A panic in fn is re-raised in the
	// callers still waiting. Use
	// github.com/alextanhongpin/core/dsync/singleflight to coordinate fills
	// across processes.
	LoadOrCreate(ctx context.Context, key string, fn func(ctx context.Context, key string) (T, time.Duration, error)) (curr T, loaded bool, err error)

	// Store sets key's value, overwriting any existing value.
	Store(ctx context.Context, key string, value T, ttl time.Duration) error

	// StoreOnce sets key's value only if the key does not exist; otherwise it
	// returns ErrExists.
	StoreOnce(ctx context.Context, key string, value T, ttl time.Duration) error

	// Exists reports whether key exists.
	Exists(ctx context.Context, key string) (bool, error)

	// TTL returns the remaining time to live for key. Like Redis PTTL it
	// returns -1 (nanosecond) if the key has no expiry and -2 if the key does
	// not exist.
	TTL(ctx context.Context, key string) (time.Duration, error)

	// Expire sets a new TTL on an existing key; ttl <= 0 deletes the key.
	// It returns ErrNotExist if the key does not exist.
	Expire(ctx context.Context, key string, ttl time.Duration) error

	// Delete removes keys and returns how many existed. Missing keys are not
	// an error.
	Delete(ctx context.Context, keys ...string) (int64, error)
}

// loadOrCreate implements LoadOrCreate for the byte backends. It coalesces
// fills per key within group. Fills are detached from the callers: if they were
// canceled with their caller, then once fills take longer than the callers'
// deadline nothing is ever cached, and the misses keep the source overloaded.
func loadOrCreate(ctx context.Context, group *singleflight.Group, s Storage[[]byte], key string, create func(context.Context, string) ([]byte, time.Duration, error)) ([]byte, bool, error) {
	if create == nil {
		return nil, false, errors.New("cache: create is required")
	}
	if err := context.Cause(ctx); err != nil {
		return nil, false, err
	}
	curr, err := s.Load(ctx, key)
	if err == nil {
		return curr, true, nil
	}
	if !errors.Is(err, ErrNotExist) {
		return nil, false, err
	}
	created := false
	ch := group.DoChan(key, detach(ctx, func(ctx context.Context) (any, error) {
		// A previous flight may have filled the key since the check above.
		curr, err := s.Load(ctx, key)
		if err == nil {
			return curr, nil
		}
		if !errors.Is(err, ErrNotExist) {
			return nil, err
		}
		value, ttl, err := create(ctx, key)
		if err != nil {
			return nil, err
		}
		curr, loaded, err := s.LoadOrStore(ctx, key, value, ttl)
		created = err == nil && !loaded
		return curr, err
	}))
	select {
	case <-ctx.Done():
		return nil, false, context.Cause(ctx)
	case res := <-ch:
		if p, ok := res.Err.(*fillPanic); ok {
			panic(p)
		}
		if res.Err != nil {
			return nil, false, res.Err
		}
		// Callers share the singleflight result; give each its own copy.
		return slices.Clone(res.Val.([]byte)), !created, nil
	}
}

// abandonedFillTimeout is how long a fill may continue after the caller that
// started it gave up.
const abandonedFillTimeout = 30 * time.Second

// fillPanic carries a panic from the fill goroutine to the waiting callers.
type fillPanic struct {
	value any
	stack []byte
}

func (p *fillPanic) Error() string {
	return fmt.Sprintf("cache: create panicked: %v\n\n%s", p.value, p.stack)
}

// Unwrap returns the panic value if it is an error.
func (p *fillPanic) Unwrap() error {
	err, _ := p.value.(error)
	return err
}

// detach returns a function that runs fill with a context that outlives ctx by
// abandonedFillTimeout. A panic or runtime.Goexit in fill becomes an error;
// singleflight.DoChan would crash the process or never answer.
func detach(ctx context.Context, fill func(context.Context) (any, error)) func() (any, error) {
	return func() (val any, err error) {
		fillCtx, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
		defer cancel(nil)
		stop := context.AfterFunc(ctx, func() {
			timer := time.NewTimer(abandonedFillTimeout)
			defer timer.Stop()
			select {
			case <-timer.C:
				cancel(context.DeadlineExceeded)
			case <-fillCtx.Done():
			}
		})
		defer stop()

		done := make(chan struct{})
		go func() {
			defer close(done)
			err = errors.New("cache: create exited its goroutine")
			defer func() {
				if r := recover(); r != nil {
					err = &fillPanic{value: r, stack: debug.Stack()}
				}
			}()
			val, err = fill(fillCtx)
		}()
		<-done
		return val, err
	}
}
