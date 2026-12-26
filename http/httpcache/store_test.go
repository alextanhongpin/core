package httpcache_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/http/httpcache"
)

func has(s *httpcache.MemoryStore, key string) bool {
	_, ok, _ := s.Get(context.Background(), key)
	return ok
}

func TestMemoryStoreEviction(t *testing.T) {
	ctx := t.Context()
	s := httpcache.NewMemoryStore(3000) // Room for two items of 1000 bytes.
	value := make([]byte, 1000)
	for _, key := range []string{"a", "b"} {
		if err := s.Set(ctx, key, value, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	has(s, "a") // Now b is the least recently used.
	s.Set(ctx, "c", value, time.Minute)
	if !has(s, "a") || has(s, "b") || !has(s, "c") {
		t.Errorf("a = %t, b = %t, c = %t", has(s, "a"), has(s, "b"), has(s, "c"))
	}

	// An item that can never fit is refused without evicting the others, but the
	// value it was to replace is gone.
	if err := s.Set(ctx, "a", make([]byte, 3000), time.Minute); err == nil {
		t.Error("oversized item accepted")
	}
	if has(s, "a") || !has(s, "c") {
		t.Errorf("a = %t, c = %t", has(s, "a"), has(s, "c"))
	}
}

func TestMemoryStoreCountsTinyItems(t *testing.T) {
	s := httpcache.NewMemoryStore(10_000)
	kept := 0
	for i := range 1000 {
		s.Set(t.Context(), fmt.Sprint(i), nil, time.Minute)
	}
	for i := range 1000 {
		if has(s, fmt.Sprint(i)) {
			kept++
		}
	}
	if kept == 0 || kept > 40 {
		t.Errorf("kept %d empty items in 10 kB", kept)
	}
}

func TestMemoryStoreExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := httpcache.NewMemoryStore(0)
		s.Set(t.Context(), "a", nil, time.Second)
		if !has(s, "a") {
			t.Error("missing before its TTL")
		}
		time.Sleep(time.Second)
		if has(s, "a") {
			t.Error("present after its TTL")
		}
	})
}

func TestMemoryStoreConcurrent(t *testing.T) {
	s := httpcache.NewMemoryStore(2000)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 200 {
				key := fmt.Sprint((i + j) % 10)
				s.Set(t.Context(), key, []byte(key), time.Minute)
				if v, ok, _ := s.Get(t.Context(), key); ok && string(v) != key {
					t.Errorf("Get(%s) = %s", key, v)
				}
			}
		})
	}
	wg.Wait()
}
