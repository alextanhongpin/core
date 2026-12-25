package cache_test

import (
	"errors"
	"github.com/alextanhongpin/core/dsync/cache"
	"testing"
	"time"
)

func TestFSExpiryResetDeleteAndSize(t *testing.T) {
	dir := t.TempDir()
	f, err := cache.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, key := range []string{"a", "b"} {
		if err := f.Store(t.Context(), key, []byte(key), time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Store(t.Context(), "a", []byte("persistent"), 0); err != nil {
		t.Fatal(err)
	}
	if ttl, err := f.TTL(t.Context(), "a"); err != nil || ttl != -1 {
		t.Fatalf("stale TTL: %v %v", ttl, err)
	}
	if err := f.Expire(t.Context(), "b", time.Hour); err != nil {
		t.Fatal(err)
	}
	if n, err := f.Size(t.Context()); err != nil || n != 2 {
		t.Fatalf("size %d %v", n, err)
	}
	if n, err := f.Delete(t.Context(), "a", "b", "missing"); err != nil || n != 2 {
		t.Fatalf("delete %d %v", n, err)
	}
}
func TestFSExpiredEntryIsRemoved(t *testing.T) {
	f, err := cache.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Store(t.Context(), "k", []byte("v"), time.Nanosecond)
	if _, err := f.Load(t.Context(), "k"); !errors.Is(err, cache.ErrNotExist) {
		t.Fatal(err)
	}
	if n, err := f.Size(t.Context()); err != nil || n != 0 {
		t.Fatalf("expired file retained: %d %v", n, err)
	}
}
func TestFSStorage(t *testing.T) {
	f, err := cache.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	testStorage(t, f)
}

func TestFSClosed(t *testing.T) {
	f, err := cache.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Store(t.Context(), "k", nil, 0); !errors.Is(err, cache.ErrClosed) {
		t.Fatal(err)
	}
	if _, err := f.Delete(t.Context(), "k"); !errors.Is(err, cache.ErrClosed) {
		t.Fatal(err)
	}
}
