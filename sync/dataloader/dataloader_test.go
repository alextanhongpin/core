package dataloader_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/alextanhongpin/core/sync/dataloader"
	"github.com/stretchr/testify/assert"
)

func TestDataLoader(t *testing.T) {
	valid := []string{"1", "2", "3", "4", "5", "4", "3", "2", "1"}
	invalid := []string{"1", "2", "3", "4", "5", "4", "3", "2", "a"}
	tests := []struct {
		name string
		keys []string
		fail bool // batchFn returns errors.ErrUnsupported
		many bool // use LoadMany instead of concurrent Load calls
	}{
		{name: "ok", keys: valid},
		{name: "invalid", keys: invalid},
		{name: "error", keys: valid, fail: true},
		{name: "many", keys: valid, many: true},
		{name: "many invalid", keys: invalid, many: true},
		{name: "many error", keys: valid, fail: true, many: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			batchFn := func(ctx context.Context, keys []string) (map[string]int, error) {
				if tt.fail {
					return nil, errors.ErrUnsupported
				}
				m := make(map[string]int)
				for _, k := range keys {
					if n, err := strconv.Atoi(k); err == nil {
						m[k] = n
					}
				}
				return m, nil
			}
			dl, stop := dataloader.MustNew(t.Context(), batchFn, dataloader.Config{
				BatchInterval: 16 * time.Millisecond,
				BatchSize:     5,
			})
			defer stop()

			var res []*dataloader.Result[string, int]
			if tt.many {
				var err error
				res, err = dl.LoadMany(tt.keys...)
				if err != nil {
					t.Fatalf("LoadMany: %v", err)
				}
			} else {
				res = make([]*dataloader.Result[string, int], len(tt.keys))
				var wg sync.WaitGroup
				for i, k := range tt.keys {
					wg.Go(func() {
						time.Sleep(time.Duration(i) * time.Millisecond)
						v, err := dl.Load(k)
						res[i] = &dataloader.Result[string, int]{Key: k, Value: v, Error: err}
					})
				}
				wg.Wait()
			}

			if len(res) != len(tt.keys) {
				t.Fatalf("got %d results, want %d", len(res), len(tt.keys))
			}
			for i, k := range tt.keys {
				r := res[i]
				if r.Key != k {
					t.Errorf("result %d: key = %q, want %q", i, r.Key, k)
				}
				n, convErr := strconv.Atoi(k)
				switch {
				case tt.fail:
					if !errors.Is(r.Error, errors.ErrUnsupported) {
						t.Errorf("key %q: err = %v, want %v", k, r.Error, errors.ErrUnsupported)
					}
				case convErr != nil:
					if !errors.Is(r.Error, dataloader.ErrNotFound) {
						t.Errorf("key %q: err = %v, want %v", k, r.Error, dataloader.ErrNotFound)
					}
				default:
					if r.Error != nil || r.Value != n {
						t.Errorf("key %q: got (%d, %v), want (%d, nil)", k, r.Value, r.Error, n)
					}
				}
			}
		})
	}
}

func TestDataloader_Func(t *testing.T) {
	ctx := t.Context()

	type User struct {
		ID   int
		Name string
	}

	var batches int
	batchFn := func(ctx context.Context, keys []string) (res map[string]User, err error) {
		batches++
		t.Log("Loading", keys)
		slices.Sort(keys)
		m := make(map[string]User)
		for i, k := range keys {
			m[k] = User{ID: i, Name: k}
		}

		return m, nil
	}

	fn := func(ctx context.Context, u User) (string, error) {
		return fmt.Sprintf("hi, %s", u.Name), nil
	}

	dl, stop := dataloader.MustNew(ctx, batchFn, dataloader.Config{
		BatchInterval: 16 * time.Millisecond,
		BatchSize:     5,
	})
	defer stop()

	f := dataloader.Func(fn, dl)

	var wg sync.WaitGroup
	for _, name := range []string{"alice", "bob", "john"} {
		wg.Go(func() {
			t.Log(f(ctx, name))
		})
	}
	for _, name := range []string{"alice", "bob", "charles"} {
		wg.Go(func() {
			t.Log(f(ctx, name))
		})
	}
	wg.Wait()

	runtime.GC()

	t.Log("after GC")
	for _, name := range []string{"alice", "bob", "john"} {
		wg.Go(func() {
			t.Log(f(ctx, name))
		})
	}
	wg.Wait()
	if want, got := batches, 2; want != got {
		t.Fatalf("want %d batches, got %d", want, got)
	}
}

func TestDataloader_ErrNotFound(t *testing.T) {
	ctx := t.Context()
	is := assert.New(t)
	dl, stop := newDataloader(ctx, func(ctx context.Context, keys []string) (map[string]int, error) {
		return newBatchFn(ctx, nil)
	})
	defer stop()

	v, err := dl.Load("1")
	is.Empty(v)
	is.ErrorIs(err, dataloader.ErrNotFound)
}

func TestDataloader_ErrCanceled(t *testing.T) {
	ctx := t.Context()
	is := assert.New(t)
	dl, stop := newDataloader(ctx, newBatchFn)
	stop()

	v, err := dl.Load("1")
	is.Empty(v)
	is.ErrorIs(err, dataloader.ErrCanceled)
}

func TestDataloader_Error(t *testing.T) {
	ctx := t.Context()
	is := assert.New(t)
	dl, stop := newDataloader(ctx, newBatchFn)
	defer stop()

	v, err := dl.Load("abc")
	is.Empty(v)
	is.Error(err)
	t.Log(err)
}

func newDataloader(ctx context.Context, batchFn func(context.Context, []string) (map[string]int, error)) (*dataloader.DataLoader[string, int], func()) {
	return dataloader.MustNew(ctx, batchFn, dataloader.Config{
		BatchInterval: 16 * time.Millisecond,
		BatchSize:     5,
	})
}

func newBatchFn(ctx context.Context, keys []string) (map[string]int, error) {
	m := make(map[string]int)
	for _, k := range keys {
		n, err := strconv.Atoi(k)
		if err != nil {
			return nil, err
		}
		m[k] = n
	}

	return m, nil
}
