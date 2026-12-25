package singleflight

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync/atomic"
	"time"
)

// abandonedFillTimeout is how long a fill may continue after its caller gave up.
const abandonedFillTimeout = 30 * time.Second

// fillPanic carries a panic from the fill goroutine to the caller.
type fillPanic struct {
	value any
	stack []byte
}

func (p *fillPanic) Error() string {
	return fmt.Sprintf("singleflight: getter panicked: %v\n\n%s", p.value, p.stack)
}

// Unwrap returns the panic value if it is an error.
func (p *fillPanic) Unwrap() error {
	err, _ := p.value.(error)
	return err
}

// doFill is group.Do for a cache fill. It returns as soon as ctx ends, but if
// fn has started by then, fn gets abandonedFillTimeout to finish. If fills were
// canceled with their caller, then once they take longer than the callers'
// deadline nothing is ever cached, and the misses keep the source overloaded.
// A caller that is still waiting for the lease or another leader just stops.
func (g *Group) doFill(ctx context.Context, key string, fn func(context.Context) error) (bool, error) {
	fillCtx, cancel := context.WithCancelCause(context.WithoutCancel(ctx))

	// Claimed once: by fn when it starts, or by ctx ending before that.
	var claimed atomic.Bool
	stop := context.AfterFunc(ctx, func() {
		if claimed.CompareAndSwap(false, true) {
			cancel(context.Cause(ctx))
			return
		}
		timer := time.NewTimer(abandonedFillTimeout)
		defer timer.Stop()
		select {
		case <-timer.C:
			cancel(context.DeadlineExceeded)
		case <-fillCtx.Done():
		}
	})

	type result struct {
		did bool
		err error
	}
	done := make(chan result, 1)
	go func() {
		// Reported if fn calls runtime.Goexit.
		res := result{err: errors.New("singleflight: getter exited its goroutine")}
		defer func() {
			if r := recover(); r != nil {
				res = result{err: &fillPanic{value: r, stack: debug.Stack()}}
			}
			stop()
			cancel(nil)
			done <- res
		}()
		did, err := g.Do(fillCtx, key, func(work context.Context) error {
			if !claimed.CompareAndSwap(false, true) {
				return context.Cause(ctx)
			}
			return fn(work)
		})
		res = result{did, err}
	}()

	select {
	case <-ctx.Done():
		return false, context.Cause(ctx)
	case res := <-done:
		if p, ok := res.err.(*fillPanic); ok {
			panic(p)
		}
		return res.did, res.err
	}
}
