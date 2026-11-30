package throttle

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// TestThrottle schedules calls away from slot-release boundaries in virtual time.
func TestThrottle(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want []error
	}{
		{"ok", Config{Limit: 1}, []error{nil, ErrCapacityExceeded, nil}},
		{"backlog", Config{Limit: 1, BacklogLimit: 1}, []error{nil, ErrTimeout, nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cfg := tt.cfg
				cfg.BacklogTimeout = 10 * time.Millisecond
				th := MustNew(cfg)

				fn := Func(func(ctx context.Context, req any) (any, error) {
					time.Sleep(20 * time.Millisecond)
					return nil, nil
				}, th)

				var wg sync.WaitGroup
				got := make([]error, 3)
				for i, delay := range []time.Duration{0, 5 * time.Millisecond, 25 * time.Millisecond} {
					wg.Go(func() {
						time.Sleep(delay)
						_, got[i] = fn(context.Background(), nil)
					})
				}
				wg.Wait()
				for i := range got {
					if !errors.Is(got[i], tt.want[i]) {
						t.Errorf("call %d: err = %v, want %v", i, got[i], tt.want[i])
					}
				}
			})
		})
	}
}
