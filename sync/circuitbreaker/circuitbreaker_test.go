package circuitbreaker_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/sync/circuitbreaker"
)

type step struct {
	err    error  // expected error from the call
	status string // expected status after the call
}

func TestCircuitBreaker(t *testing.T) {
	var (
		fail   = errors.ErrUnsupported
		opened = circuitbreaker.ErrOpened
	)
	repeat := func(s step) []step { return []step{s, s, s, s} }

	tests := []struct {
		name   string
		status string
		fail   bool
		calls  []step // four calls through Func
		sleep  []step // four successful Do calls after OpenTimeout, if set
	}{
		{name: "closed error", status: "closed", fail: true, calls: []step{
			{fail, "closed"}, {fail, "closed"}, {fail, "opened"}, {opened, "opened"},
		}},
		{name: "disabled", status: "disabled", calls: repeat(step{nil, "disabled"})},
		{name: "disabled error", status: "disabled", fail: true, calls: repeat(step{fail, "disabled"})},
		{name: "forced-open", status: "forced-open", calls: repeat(step{opened, "forced-open"})},
		{name: "forced-open error", status: "forced-open", fail: true, calls: repeat(step{opened, "forced-open"})},
		{name: "half-opened", status: "half-open", calls: []step{
			{nil, "half-open"}, {nil, "half-open"}, {nil, "closed"}, {nil, "closed"},
		}},
		{name: "half-opened error", status: "half-open", fail: true, calls: []step{
			{fail, "opened"}, {opened, "opened"}, {opened, "opened"}, {opened, "opened"},
		}},
		{name: "opened", status: "opened", calls: repeat(step{opened, "opened"})},
		{name: "opened error", status: "opened", fail: true, calls: repeat(step{opened, "opened"})},
		{
			name: "opened error sleep", status: "opened", fail: true,
			calls: repeat(step{opened, "opened"}),
			sleep: []step{{nil, "half-open"}, {nil, "half-open"}, {nil, "closed"}, {nil, "closed"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cb := newCircuitbreaker()
				cb.SetStatus(circuitbreaker.ParseStatus(tt.status))
				h := circuitbreaker.Func(func(ctx context.Context, name string) (string, error) {
					if tt.fail {
						return "", fail
					}
					return name, nil
				}, cb)

				check := func(i int, want step, err error) {
					t.Helper()
					if !errors.Is(err, want.err) || (want.err == nil && err != nil) {
						t.Errorf("call %d: err = %v, want %v", i, err, want.err)
					}
					if got := cb.Status().String(); got != want.status {
						t.Errorf("call %d: status = %q, want %q", i, got, want.status)
					}
				}
				for i, want := range tt.calls {
					res, err := h(t.Context(), "ok")
					check(i, want, err)
					if want.err == nil && res != "ok" {
						t.Errorf("call %d: result = %q, want %q", i, res, "ok")
					}
				}
				if tt.sleep != nil {
					time.Sleep(100 * time.Millisecond)
					for i, want := range tt.sleep {
						check(i, want, cb.Do(func() error { return nil }))
					}
				}
			})
		})
	}
}

func newCircuitbreaker() *circuitbreaker.CircuitBreaker {
	cfg := circuitbreaker.DefaultConfig()
	cfg.FailureThreshold = 3
	cfg.SuccessThreshold = 3
	cfg.OpenTimeout = 100 * time.Millisecond

	return circuitbreaker.MustNew(cfg)
}
