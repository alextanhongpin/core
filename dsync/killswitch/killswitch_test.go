package killswitch_test

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alextanhongpin/core/dsync/killswitch"
	"github.com/alextanhongpin/dbtx/testing/redistest"
	redis "github.com/redis/go-redis/v9"
)

const image = "redis:8.10.1"

func TestMain(m *testing.M) {
	stop := redistest.Init(redistest.Options{Image: image})
	code := m.Run()
	stop()
	os.Exit(code)
}

// replica returns switches with their own client, on a hash of this test.
func replica(t *testing.T, cfg killswitch.Config) (*killswitch.Switches, *redis.Client) {
	t.Helper()
	client := redistest.Client(t)
	cfg.Key = t.Name()
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	return killswitch.MustNew(client, cfg), client
}

// start calls Run and stops it at the end of the test.
func start(t *testing.T, s *killswitch.Switches) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("Run did not stop with its context")
		}
	})
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestTurnOffAndOn(t *testing.T) {
	s, client := replica(t, killswitch.Config{})
	ctx := t.Context()

	must(t, s.TurnOff(ctx, "checkout", "INC-42"))
	must(t, s.TurnOff(ctx, "search", "")) // Off without a reason.
	want := map[string]string{"checkout": "INC-42", "search": ""}
	if got := s.All(); !maps.Equal(got, want) {
		t.Fatalf("All = %v, want %v", got, want)
	}
	if got := client.HGetAll(ctx, t.Name()).Val(); !maps.Equal(got, want) {
		t.Fatalf("Redis = %v, want %v", got, want)
	}
	if !s.IsOff("search") || s.IsOff("unknown") {
		t.Fatal("IsOff is wrong")
	}
	err := s.Check("checkout")
	if !errors.Is(err, killswitch.ErrOff) || strings.Contains(err.Error(), "INC-42") {
		t.Fatalf("Check = %v, want ErrOff without the reason", err)
	}

	must(t, s.TurnOn(ctx, "checkout"))
	must(t, s.TurnOn(ctx, "checkout")) // Already on.
	must(t, s.Check("checkout"))
	if client.HExists(ctx, t.Name(), "checkout").Val() {
		t.Fatal("still off in Redis")
	}

	clear(s.All()) // A copy: this changes nothing.
	if !s.IsOff("search") {
		t.Fatal("All returned the internal map")
	}
}

func TestTwoReplicas(t *testing.T) {
	a, client := replica(t, killswitch.Config{Interval: 10 * time.Millisecond})
	b, _ := replica(t, killswitch.Config{Interval: 10 * time.Millisecond})
	start(t, a)
	start(t, b)
	ctx := t.Context()

	must(t, a.TurnOff(ctx, "checkout", ""))
	if !a.IsOff("checkout") {
		t.Fatal("not in effect right away in the same process")
	}
	eventually(t, "b sees the change", func() bool { return b.IsOff("checkout") })
	must(t, b.TurnOn(ctx, "checkout"))
	eventually(t, "a sees the change", func() bool { return !a.IsOff("checkout") })

	// The redis-cli way.
	must(t, client.Do(ctx, "HSET", t.Name(), "search", "slow").Err())
	eventually(t, "both see HSET", func() bool { return a.IsOff("search") && b.IsOff("search") })
	must(t, client.Do(ctx, "HDEL", t.Name(), "search").Err())
	eventually(t, "both see HDEL", func() bool { return !a.IsOff("search") && !b.IsOff("search") })
}

func TestRedisDown(t *testing.T) {
	// A Redis of our own to stop. The dialer then moves to the shared one, as
	// if Redis came back with other data.
	own, err := redistest.Run(image, 5*time.Minute)
	must(t, err)
	stop := own.Stop
	t.Cleanup(func() {
		if stop != nil {
			stop()
		}
	})
	var addr atomic.Value
	addr.Store(own.Addr)
	client := redis.NewClient(&redis.Options{
		ContextTimeoutEnabled: true,
		Dialer: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, addr.Load().(string))
		},
	})
	t.Cleanup(func() { client.Close() })

	errs := make(chan error, 1)
	cfg := killswitch.Config{
		Key:      t.Name(),
		Interval: 10 * time.Millisecond,
		OnError: func(err error) {
			select {
			case errs <- err:
			default:
			}
		},
	}
	s := killswitch.MustNew(client, cfg)
	must(t, s.TurnOff(t.Context(), "checkout", ""))
	start(t, s)

	must(t, stop())
	stop = nil
	select {
	case <-errs:
	case <-time.After(10 * time.Second):
		t.Fatal("OnError was not called")
	}
	if !s.IsOff("checkout") {
		t.Fatal("the last known state was lost")
	}
	if err := s.TurnOff(t.Context(), "search", ""); err == nil || s.IsOff("search") {
		t.Fatalf("TurnOff = %v, off = %t, want an error and no change", err, s.IsOff("search"))
	}
	if err := s.TurnOn(t.Context(), "checkout"); err == nil || !s.IsOff("checkout") {
		t.Fatalf("TurnOn = %v, want an error and no change", err)
	}

	// A process that starts now has nothing switched off, and can tell.
	fresh := killswitch.MustNew(client, cfg)
	if err := fresh.Load(t.Context()); err == nil || fresh.IsOff("checkout") {
		t.Fatalf("Load = %v, want an error and nothing off", err)
	}

	addr.Store(redistest.Addr())
	eventually(t, "Run recovers", func() bool { return !s.IsOff("checkout") })
}

func TestLoadWrongType(t *testing.T) {
	s, client := replica(t, killswitch.Config{})
	must(t, client.Set(t.Context(), t.Name(), "x", time.Minute).Err())
	if err := s.Load(t.Context()); err == nil || !strings.Contains(err.Error(), "WRONGTYPE") {
		t.Fatalf("Load = %v, want WRONGTYPE", err)
	}
}

// hold keeps the first HGETALL, after Redis replied, until release is closed.
type hold struct {
	used             atomic.Bool
	replied, release chan struct{}
}

func (h *hold) DialHook(next redis.DialHook) redis.DialHook { return next }

func (h *hold) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func (h *hold) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if cmd.Name() == "hgetall" && h.used.CompareAndSwap(false, true) {
			close(h.replied)
			<-h.release
		}
		return err
	}
}

func TestRefreshInFlightDoesNotUndoChange(t *testing.T) {
	s, client := replica(t, killswitch.Config{})
	h := &hold{replied: make(chan struct{}), release: make(chan struct{})}
	client.AddHook(h)

	loaded, changed := make(chan error, 1), make(chan error, 1)
	go func() { loaded <- s.Load(context.Background()) }()
	<-h.replied // The refresh now holds a reply without the change below.

	// Waiting for the refresh stops with the caller's context.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := s.TurnOff(ctx, "search", ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("TurnOff = %v, want DeadlineExceeded", err)
	}

	go func() { changed <- s.TurnOff(context.Background(), "checkout", "") }()
	time.Sleep(100 * time.Millisecond) // Time to go wrong.
	close(h.release)
	must(t, <-loaded)
	must(t, <-changed)
	if !s.IsOff("checkout") {
		t.Fatal("an older refresh undid the change")
	}
}

func TestInvalid(t *testing.T) {
	client := redistest.Client(t)
	if _, err := killswitch.New(nil, killswitch.Config{}); err == nil {
		t.Error("nil client accepted")
	}
	for _, cfg := range []killswitch.Config{{Interval: -1}, {Timeout: -1}, {RetryAfter: -1}} {
		if _, err := killswitch.New(client, cfg); err == nil {
			t.Errorf("accepted %+v", cfg)
		}
	}
	s := killswitch.MustNew(client, killswitch.Config{})
	if err := s.TurnOff(t.Context(), "", ""); !errors.Is(err, killswitch.ErrEmptyName) {
		t.Errorf("TurnOff = %v", err)
	}
	if err := s.TurnOn(t.Context(), ""); !errors.Is(err, killswitch.ErrEmptyName) {
		t.Errorf("TurnOn = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("Middleware accepted an empty name")
		}
	}()
	s.Middleware("")
}
