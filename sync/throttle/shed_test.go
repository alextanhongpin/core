package throttle_test

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/alextanhongpin/core/sync/throttle"
)

// Bursts of each priority arrive while admitted calls keep running, so the
// number admitted must be exact.
func TestShedderShedsLowPriorityFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var rejected [3]atomic.Int64
		s := throttle.MustNewShedder(throttle.ShedderConfig{
			Limit: 10, // Normal 9, Low 5.
			OnReject: func(_ context.Context, p throttle.Priority) {
				rejected[p].Add(1)
			},
		})
		var running atomic.Int64
		release := make(chan struct{})
		burst := func(p throttle.Priority, wantRunning int64) {
			t.Helper()
			for range 100 {
				go s.Do(context.Background(), p, func(context.Context) error {
					running.Add(1)
					defer running.Add(-1)
					<-release
					return nil
				})
			}
			synctest.Wait()
			if got := running.Load(); got != wantRunning {
				t.Errorf("after %s burst: %d running, want %d", p, got, wantRunning)
			}
		}
		burst(throttle.Low, 5)
		burst(throttle.Normal, 9)
		burst(throttle.Low, 9)
		burst(throttle.Critical, 10)
		for p, want := range map[throttle.Priority]int64{throttle.Low: 195, throttle.Normal: 96, throttle.Critical: 99} {
			if got := rejected[p].Load(); got != want {
				t.Errorf("%s: %d rejections observed, want %d", p, got, want)
			}
		}
		close(release)
		synctest.Wait()

		release = make(chan struct{})
		burst(throttle.Low, 5) // All slots came back.
		close(release)
	})
}

// Slots are taken and released concurrently; no limit may be exceeded.
func TestShedderConcurrentLimits(t *testing.T) {
	s := throttle.MustNewShedder(throttle.ShedderConfig{Limit: 6, NormalLimit: 4, LowLimit: 2})
	var low, normalAndLow, all atomic.Int64
	enter := func(n *atomic.Int64, limit int64) {
		if got := n.Add(1); got > limit {
			t.Errorf("%d calls running, limit %d", got, limit)
		}
	}
	var wg sync.WaitGroup
	for i := range 30 {
		p := throttle.Priority(i % 3)
		wg.Go(func() {
			for range 2000 {
				s.Do(context.Background(), p, func(context.Context) error {
					enter(&all, 6)
					defer all.Add(-1)
					if p != throttle.Critical {
						enter(&normalAndLow, 4)
						defer normalAndLow.Add(-1)
					}
					if p == throttle.Low {
						enter(&low, 2)
						defer low.Add(-1)
					}
					runtime.Gosched()
					return nil
				})
			}
		})
	}
	wg.Wait()
}

func TestShedderDo(t *testing.T) {
	s := throttle.MustNewShedder(throttle.ShedderConfig{
		Limit: 2, NormalLimit: 2, LowLimit: 1,
		OnReject: func(_ context.Context, p throttle.Priority) {
			if p != throttle.Low {
				t.Errorf("rejected %s", p)
			}
		},
	})
	errWork := errors.New("work")
	err := s.Do(t.Context(), throttle.Critical, func(ctx context.Context) error {
		unexpected := func(context.Context) error { t.Error("ran"); return nil }
		if err := s.Do(ctx, throttle.Priority(99), unexpected); err != throttle.ErrCapacityExceeded {
			t.Errorf("unknown priority: err = %v, want it treated as Low", err)
		}
		canceled, cancel := context.WithCancelCause(ctx)
		cancel(errWork)
		if err := s.Do(canceled, throttle.Normal, unexpected); err != errWork {
			t.Errorf("canceled: err = %v", err)
		}
		return s.Do(ctx, throttle.Normal, func(context.Context) error { return errWork })
	})
	if err != errWork {
		t.Errorf("err = %v, want the callback's error", err)
	}
}

func TestShedderConfig(t *testing.T) {
	for _, cfg := range []throttle.ShedderConfig{
		{Limit: 2},
		{Limit: math.MaxInt},
		{Limit: 1, NormalLimit: 1, LowLimit: 1},
		{Limit: 100, NormalLimit: 10}, // LowLimit defaults to 10, not 50.
	} {
		if _, err := throttle.NewShedder(cfg); err != nil {
			t.Errorf("%+v: %v", cfg, err)
		}
	}
	for name, cfg := range map[string]throttle.ShedderConfig{
		"no limit":           {},
		"negative limit":     {Limit: -1},
		"no slot for normal": {Limit: 1},
		"no slot for low":    {Limit: 1, NormalLimit: 1},
		"negative normal":    {Limit: 10, NormalLimit: -1, LowLimit: 1},
		"negative low":       {Limit: 10, LowLimit: -1},
		"low above normal":   {Limit: 10, NormalLimit: 5, LowLimit: 6},
		"normal above limit": {Limit: 10, NormalLimit: 11},
	} {
		if s, err := throttle.NewShedder(cfg); err == nil || s != nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestShedHTTP(t *testing.T) {
	var h http.Handler
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	h = throttle.ShedHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/busy": // Sends requests while holding one of the two slots.
			if rec := get("/report"); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "1" {
				t.Errorf("low: status = %d, Retry-After = %q", rec.Code, rec.Header().Get("Retry-After"))
			}
			if rec := get("/pay"); rec.Code != http.StatusNoContent {
				t.Errorf("critical: status = %d", rec.Code)
			}
		case "/panic":
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusNoContent)
	}), throttle.MustNewShedder(throttle.ShedderConfig{Limit: 2}), func(r *http.Request) throttle.Priority {
		if r.URL.Path == "/report" {
			return throttle.Low
		}
		return throttle.Critical
	})

	func() {
		defer func() {
			if recover() != http.ErrAbortHandler {
				t.Error("panic was swallowed")
			}
		}()
		get("/panic")
	}()
	if rec := get("/report"); rec.Code != http.StatusNoContent {
		t.Errorf("idle: status = %d: slot was not released after a panic", rec.Code)
	}
	if rec := get("/busy"); rec.Code != http.StatusNoContent {
		t.Errorf("busy: status = %d", rec.Code)
	}
}
