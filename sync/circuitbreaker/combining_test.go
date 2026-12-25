package circuitbreaker_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/sync/circuitbreaker"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestIgnoredErrorIsNotCounted(t *testing.T) {
	if circuitbreaker.Ignore(nil) != nil {
		t.Fatal("Ignore(nil) must be nil")
	}
	cb := circuitbreaker.MustNew(circuitbreaker.Config{FailureThreshold: 1})
	for _, status := range []circuitbreaker.Status{circuitbreaker.Closed, circuitbreaker.HalfOpen, circuitbreaker.Disabled} {
		cb.SetStatus(status)
		if err := cb.Do(func() error { return circuitbreaker.Ignore(io.EOF) }); err != io.EOF {
			t.Fatalf("%v: got %T %v, want the original error", status, err, err)
		}
		if got := cb.Status(); got != status {
			t.Fatalf("status changed from %v to %v", status, got)
		}
	}
}

// Regression: clients that disconnected opened the breaker.
func TestFuncIgnoresOnlyCallerCancellation(t *testing.T) {
	cb := circuitbreaker.MustNew(circuitbreaker.Config{FailureThreshold: 1})
	fn := circuitbreaker.Func(func(ctx context.Context, err error) (int, error) { return 0, err }, cb)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fn(ctx, context.Canceled); err != context.Canceled {
		t.Fatal(err)
	}
	if got := cb.Status(); got != circuitbreaker.Closed {
		t.Fatalf("caller cancellation counted: %v", got)
	}
	// The caller is still there, so the dependency canceled.
	if _, err := fn(t.Context(), context.Canceled); err != context.Canceled {
		t.Fatal(err)
	}
	if got := cb.Status(); got != circuitbreaker.Opened {
		t.Fatalf("dependency failure not counted: %v", got)
	}
}

func TestFailedResponseIsReturnedAndCounted(t *testing.T) {
	cb := circuitbreaker.MustNew(circuitbreaker.Config{FailureThreshold: 1})
	tr := circuitbreaker.NewTransporter(transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Status: "503", Header: http.Header{"Retry-After": {"1"}}, Body: io.NopCloser(strings.NewReader("busy"))}, nil
	}), cb, circuitbreaker.WithFailedResponse())
	req, _ := http.NewRequest(http.MethodGet, "http://example.test", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if body, err := io.ReadAll(resp.Body); err != nil || string(body) != "busy" || resp.Header.Get("Retry-After") != "1" {
		t.Fatalf("body=%q err=%v header=%v", body, err, resp.Header)
	}
	if _, err := tr.RoundTrip(req); !errors.Is(err, circuitbreaker.ErrOpened) {
		t.Fatalf("5xx not counted: %v", err)
	}
}

// Regression: with a fixed success window, one probe at a time of 100ms each
// finished only 10 calls per second and never reached the threshold of 20.
func TestLimitedProbesCanClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cb := circuitbreaker.MustNew(circuitbreaker.Config{HalfOpenMaxCalls: 1})
		cb.SetStatus(circuitbreaker.HalfOpen)
		for range 20 {
			if err := cb.Do(func() error { time.Sleep(100 * time.Millisecond); return nil }); err != nil {
				t.Fatal(err)
			}
		}
		if got := cb.Status(); got != circuitbreaker.Closed {
			t.Fatal(got)
		}
	})
}
