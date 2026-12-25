package cache_test

import (
	"context"
	"testing"

	"github.com/alextanhongpin/core/dsync/cache"
	"github.com/stretchr/testify/assert"
)

func TestGoFunc_Gob(t *testing.T) {
	type data struct {
		Value string `json:"value"`
	}
	var count int
	storage, err := cache.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fn := cache.GoFunc("echo", func(ctx context.Context, v string) (data, error) {
		count++
		return data{Value: v}, nil
	},
		storage,
		cache.NewGobCodec(),
	)

	ctx := t.Context()
	args := t.Name()

	is := assert.New(t)
	for range 3 {
		res, err := fn(ctx, args)
		is.NoError(err)
		is.Equal(t.Name(), res.Value)
		is.Equal(1, count)
	}
}

func TestGoFunc_JSON(t *testing.T) {
	type data struct {
		Value string `json:"value"`
	}
	var count int
	storage, err := cache.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fn := cache.GoFunc("echo", func(ctx context.Context, v string) (data, error) {
		count++
		return data{Value: v}, nil
	},
		storage,
		cache.NewJSONCodec(),
	)

	ctx := t.Context()
	args := t.Name()

	is := assert.New(t)
	for range 3 {
		res, err := fn(ctx, args)
		is.NoError(err)
		is.Equal(t.Name(), res.Value)
		is.Equal(1, count)
	}
}

func double(_ context.Context, n int64) (int64, error) { return n * 2, nil }
func triple(_ context.Context, n int64) (int64, error) { return n * 3, nil }

// Integers above 2^53 must not collide, and name separates functions.
func TestGoFunc_Keys(t *testing.T) {
	storage, err := cache.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	d := cache.GoFunc("double", double, storage, nil)
	tr := cache.GoFunc("triple", triple, storage, nil)

	is := assert.New(t)
	for _, n := range []int64{1 << 53, 1<<53 + 1} {
		v, err := d(t.Context(), n)
		is.NoError(err)
		is.Equal(n*2, v)
		v, err = tr(t.Context(), n)
		is.NoError(err)
		is.Equal(n*3, v)
	}
}
