package cache_test

import (
	"context"
	"errors"
	"io"
	"runtime"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/dsync/cache"
)

func newFS(t *testing.T) *cache.FS {
	t.Helper()
	fs, err := cache.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

// Regression: a fill that outlived its caller's deadline was discarded. Once
// loading became slower than the deadline, nothing was ever cached.
func TestFillIsStoredAfterCallerGivesUp(t *testing.T) {
	fs := newFS(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		create := func(ctx context.Context, _ string) ([]byte, time.Duration, error) {
			select {
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			case <-time.After(5 * time.Second):
				return []byte("v"), 0, nil
			}
		}
		follower := make(chan error, 1)
		go func() {
			time.Sleep(500 * time.Millisecond)
			v, loaded, err := fs.LoadOrCreate(context.Background(), "k", create)
			if err == nil && (string(v) != "v" || !loaded) {
				err = errors.New("wrong follower result")
			}
			follower <- err
		}()
		if _, _, err := fs.LoadOrCreate(ctx, "k", create); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited != time.Second {
			t.Fatalf("caller waited %v past its deadline", waited)
		}
		if err := <-follower; err != nil {
			t.Fatal("follower got the first caller's deadline:", err)
		}
		if v, err := fs.Load(t.Context(), "k"); err != nil || string(v) != "v" {
			t.Fatalf("fill was discarded: %q %v", v, err)
		}
	})
}

func TestAbandonedFillIsCanceled(t *testing.T) {
	fs := newFS(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		start, stopped := time.Now(), make(chan time.Duration, 1)
		go func() {
			fs.LoadOrCreate(ctx, "k", func(ctx context.Context, _ string) ([]byte, time.Duration, error) {
				<-ctx.Done()
				stopped <- time.Since(start)
				return nil, 0, ctx.Err()
			})
		}()
		time.Sleep(time.Minute) // a waiting caller has no time limit
		cancel()
		if d := <-stopped; d != time.Minute+30*time.Second {
			t.Fatal(d)
		}
	})
}

func TestFillPanicAndGoexitReachCaller(t *testing.T) {
	fs := newFS(t)
	func() {
		defer func() {
			if err, ok := recover().(error); !ok || !errors.Is(err, io.EOF) {
				t.Fatalf("recovered %v", err)
			}
		}()
		fs.LoadOrCreate(t.Context(), "k", func(context.Context, string) ([]byte, time.Duration, error) { panic(io.EOF) })
	}()
	_, _, err := fs.LoadOrCreate(t.Context(), "k", func(context.Context, string) ([]byte, time.Duration, error) {
		runtime.Goexit()
		return nil, 0, nil
	})
	if err == nil {
		t.Fatal("want an error")
	}
}
