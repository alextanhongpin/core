package singleflight_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alextanhongpin/core/dsync/lock"
	"github.com/alextanhongpin/core/dsync/singleflight"
	"github.com/alextanhongpin/dbtx/testing/redistest"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func leaseKeyFor(key string) string {
	return fmt.Sprintf("singleflight:lease:%x", sha256.Sum256([]byte(key)))
}

// failAfterSet lets the first SET reach Redis, then reports a timeout, as when
// the reply is lost after the command executed.
type failAfterSet struct{ fired atomic.Bool }

func (*failAfterSet) DialHook(next redis.DialHook) redis.DialHook { return next }
func (*failAfterSet) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *failAfterSet) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if cmd.Name() == "set" && h.fired.CompareAndSwap(false, true) {
			return context.DeadlineExceeded
		}
		return err
	}
}

var _ redis.Hook = (*failAfterSet)(nil)

func TestAmbiguousAcquireDoesNotLeaveLease(t *testing.T) {
	client := redistest.Client(t)
	hooked := redistest.Client(t)
	hooked.AddHook(&failAfterSet{})

	g := singleflight.MustNew(hooked, singleflight.Config{LockTTL: time.Minute})
	_, err := g.Do(t.Context(), t.Name(), func(context.Context) error {
		t.Error("callback ran without a confirmed lease")
		return nil
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.EqualValues(t, 0, client.Exists(t.Context(), leaseKeyFor(t.Name())).Val(),
		"orphaned lease would block other processes for LockTTL")
}

func TestRemoteWaitTimeoutReturnsErrTimeout(t *testing.T) {
	client := redistest.Client(t)
	// Simulate a leader in another process holding the lease.
	require.NoError(t, client.Set(t.Context(), leaseKeyFor(t.Name()), "other", time.Minute).Err())
	t.Cleanup(func() { client.Del(context.Background(), leaseKeyFor(t.Name())) })

	for _, wait := range []time.Duration{time.Nanosecond, 50 * time.Millisecond} {
		g := singleflight.MustNew(client, singleflight.Config{WaitTTL: wait})
		did, err := g.Do(t.Context(), t.Name(), func(context.Context) error {
			t.Error("follower ran")
			return nil
		})
		require.False(t, did)
		require.ErrorIs(t, err, singleflight.ErrTimeout, "WaitTTL=%v", wait)
	}
}

func TestLoadOrStoreRejectsSubMillisecondTTL(t *testing.T) {
	c := singleflight.MustNewCache[string](redistest.Client(t), singleflight.CacheConfig{})
	getter := func(context.Context) (string, error) { return "v", nil }
	for _, ttl := range []time.Duration{-time.Second, 500 * time.Microsecond} {
		_, loaded, err := c.LoadOrStore(t.Context(), t.Name(), getter, ttl)
		require.False(t, loaded)
		require.ErrorContains(t, err, "ttl must be 0 (no expiry) or at least 1ms")
	}
	_, _, err := c.LoadOrStore(t.Context(), "", getter, time.Second)
	require.ErrorContains(t, err, "key and getter are required")
}

func TestDoDidIsFalseForFailingLeaderAndLocalWaiters(t *testing.T) {
	g := singleflight.MustNew(redistest.Client(t), singleflight.Config{})
	boom := errors.New("boom")
	started := make(chan struct{})
	release := make(chan struct{})
	type result struct {
		did bool
		err error
	}
	leader := make(chan result, 1)
	go func() {
		did, err := g.Do(t.Context(), t.Name(), func(context.Context) error { close(started); <-release; return boom })
		leader <- result{did, err}
	}()
	<-started
	waiter := make(chan result, 1)
	go func() {
		did, err := g.Do(t.Context(), t.Name(), func(context.Context) error { t.Error("waiter ran"); return nil })
		waiter <- result{did, err}
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	l, w := <-leader, <-waiter
	require.False(t, l.did)
	require.ErrorIs(t, l.err, boom)
	require.False(t, w.did)
	require.ErrorIs(t, w.err, boom)
}

// A caller in another process whose leader's getter failed must try the fill
// itself rather than return redis.Nil.
func TestCacheRemoteWaiterRetriesAfterLeaderFails(t *testing.T) {
	// Two Caches have separate Groups, like two processes.
	a := singleflight.MustNewCache[string](redistest.Client(t), singleflight.CacheConfig{})
	b := singleflight.MustNewCache[string](redistest.Client(t), singleflight.CacheConfig{})
	boom := errors.New("boom")
	started, release := make(chan struct{}), make(chan struct{})
	leaderErr := make(chan error, 1)
	go func() {
		_, _, err := a.LoadOrStore(t.Context(), t.Name(), func(context.Context) (string, error) {
			close(started)
			<-release
			return "", boom
		}, time.Minute)
		leaderErr <- err
	}()
	<-started
	type result struct {
		v      string
		loaded bool
		err    error
	}
	waiter := make(chan result, 1)
	go func() {
		v, loaded, err := b.LoadOrStore(t.Context(), t.Name(), func(context.Context) (string, error) {
			return "fresh", nil
		}, time.Minute)
		waiter <- result{v, loaded, err}
	}()
	time.Sleep(30 * time.Millisecond) // let b start waiting on a's lease
	close(release)
	require.ErrorIs(t, <-leaderErr, boom)
	w := <-waiter
	require.NoError(t, w.err)
	require.Equal(t, "fresh", w.v)
	require.False(t, w.loaded)
}

// Regression: when the leader's caller canceled, every local follower failed
// with context.Canceled although its own context was fine.
func TestFollowersSurviveLeaderCancellation(t *testing.T) {
	g := singleflight.MustNew(redistest.Client(t), singleflight.Config{})
	leaderCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	leader := make(chan error, 1)
	go func() {
		_, err := g.Do(leaderCtx, t.Name(), func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		})
		leader <- err
	}()
	<-started

	var ran, did atomic.Int64
	errs := make(chan error, 5)
	for range cap(errs) {
		go func() {
			ok, err := g.Do(t.Context(), t.Name(), func(context.Context) error {
				ran.Add(1)
				time.Sleep(50 * time.Millisecond) // let the others join this flight
				return nil
			})
			if ok {
				did.Add(1)
			}
			errs <- err
		}()
	}
	time.Sleep(30 * time.Millisecond) // let the followers start waiting
	cancel()

	require.ErrorIs(t, <-leader, context.Canceled)
	for range cap(errs) {
		require.NoError(t, <-errs)
	}
	require.EqualValues(t, 1, ran.Load())
	require.EqualValues(t, 1, did.Load())
}

// Regression: waiters only checked that some lease existed, so back-to-back
// leaders kept them waiting until ErrTimeout.
func TestRemoteWaiterReturnsWhenLeaderChanges(t *testing.T) {
	client := redistest.Client(t)
	lease := leaseKeyFor(t.Name())
	require.NoError(t, client.Set(t.Context(), lease, "leader-1", time.Minute).Err())
	t.Cleanup(func() { client.Del(context.Background(), lease) })

	waiter := make(chan error, 1)
	go func() {
		g := singleflight.MustNew(client, singleflight.Config{WaitTTL: 2 * time.Second})
		_, err := g.Do(t.Context(), t.Name(), func(context.Context) error {
			t.Error("follower ran")
			return nil
		})
		waiter <- err
	}()
	time.Sleep(50 * time.Millisecond)
	select {
	case err := <-waiter:
		t.Fatalf("returned while the first leader was running: %v", err)
	default:
	}
	// The next leader takes over before the waiter can see the key missing.
	require.NoError(t, client.Set(t.Context(), lease, "leader-2", time.Minute).Err())
	require.NoError(t, <-waiter)
}

// stallRenewal delays every SET after the first (the acquisition), ignoring the
// context, like go-redis waiting for a reply without ContextTimeoutEnabled.
type stallRenewal struct{ sets atomic.Int64 }

func (*stallRenewal) DialHook(next redis.DialHook) redis.DialHook { return next }
func (*stallRenewal) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *stallRenewal) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "set" && h.sets.Add(1) > 1 {
			time.Sleep(2 * time.Second)
		}
		return next(ctx, cmd)
	}
}

// Regression: a stalled renewal kept the callback running past its lease.
func TestStalledRenewalCancelsCallbackAtExpiry(t *testing.T) {
	client := redistest.Client(t)
	client.AddHook(new(stallRenewal))
	g := singleflight.MustNew(client, singleflight.Config{LockTTL: 200 * time.Millisecond})

	start := time.Now()
	var canceledAfter time.Duration
	did, err := g.Do(t.Context(), t.Name(), func(ctx context.Context) error {
		<-ctx.Done()
		canceledAfter = time.Since(start)
		return nil
	})
	require.False(t, did)
	require.ErrorIs(t, err, lock.ErrExpired)
	require.Less(t, canceledAfter, time.Second)
}

// Regression: a fill that outlived its caller's deadline was thrown away. Once
// the source became slower than the deadline, nothing was ever cached.
func TestFillIsStoredAfterCallerGivesUp(t *testing.T) {
	client := redistest.Client(t)
	c := singleflight.MustNewCache[string](client, singleflight.CacheConfig{})
	started := make(chan struct{})
	getter := func(ctx context.Context) (string, error) {
		close(started) // panics if a second fill starts
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
			return "v", nil
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	leader := make(chan error, 1)
	start := time.Now()
	go func() {
		_, _, err := c.LoadOrStore(ctx, t.Name(), getter, time.Minute)
		leader <- err
	}()
	<-started

	// A follower whose own time runs out must not wait for the fill.
	short, cancelShort := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelShort()
	_, _, err := c.LoadOrStore(short, t.Name(), getter, time.Minute)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	follower := make(chan error, 1)
	go func() {
		v, loaded, err := c.LoadOrStore(t.Context(), t.Name(), getter, time.Minute)
		if err == nil && (v != "v" || !loaded) {
			err = fmt.Errorf("got %q loaded=%v", v, loaded)
		}
		follower <- err
	}()
	require.ErrorIs(t, <-leader, context.DeadlineExceeded)
	require.Less(t, time.Since(start), 250*time.Millisecond, "caller waited past its deadline")
	require.NoError(t, <-follower)
	require.Equal(t, `"v"`, client.Get(t.Context(), t.Name()).Val())
	require.EqualValues(t, 0, client.Exists(t.Context(), leaseKeyFor(t.Name()+":fetch")).Val(), "lease not released")
}

// A caller that gives up while waiting for another process must not take the
// lease and start a fill later.
func TestWaiterThatGaveUpDoesNotFill(t *testing.T) {
	client := redistest.Client(t)
	lease := leaseKeyFor(t.Name() + ":fetch")
	require.NoError(t, client.Set(t.Context(), lease, "other", time.Minute).Err())
	c := singleflight.MustNewCache[string](client, singleflight.CacheConfig{})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	var ran atomic.Bool
	_, _, err := c.LoadOrStore(ctx, t.Name(), func(context.Context) (string, error) { ran.Store(true); return "", nil }, time.Minute)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, client.Del(t.Context(), lease).Err())
	time.Sleep(100 * time.Millisecond)
	require.False(t, ran.Load())
	require.Zero(t, client.PubSubNumSub(t.Context(), lease).Val()[lease], "still subscribed")
}

func TestGetterPanicAndGoexitReachCaller(t *testing.T) {
	client := redistest.Client(t)
	c := singleflight.MustNewCache[string](client, singleflight.CacheConfig{})
	func() {
		defer func() {
			err, _ := recover().(error)
			require.ErrorIs(t, err, io.EOF)
		}()
		c.LoadOrStore(t.Context(), t.Name(), func(context.Context) (string, error) { panic(io.EOF) }, time.Minute)
	}()
	_, _, err := c.LoadOrStore(t.Context(), t.Name(), func(context.Context) (string, error) { runtime.Goexit(); return "", nil }, time.Minute)
	require.ErrorContains(t, err, "exited")
	require.EqualValues(t, 0, client.Exists(t.Context(), leaseKeyFor(t.Name()+":fetch")).Val(), "lease not released")
}
