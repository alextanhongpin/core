package httpcache

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"
)

// Store keeps cached responses. It must be safe for concurrent use, and must
// neither modify a value nor let it be modified.
type Store interface {
	// Get returns the value for key, or ok=false if there is none.
	Get(ctx context.Context, key string) (value []byte, ok bool, err error)

	// Set stores value for ttl, which is always positive.
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
}

const (
	defaultStoreBytes = 64 << 20

	// itemOverhead is roughly what an item costs besides its key and value, so
	// that many tiny items cannot exceed the limit either.
	itemOverhead = 256
)

// MemoryStore is a Store in process memory. When it is full, the least recently
// used items are evicted.
type MemoryStore struct {
	max int

	mu    sync.Mutex
	size  int
	items map[string]*list.Element
	lru   *list.List // Of *memoryItem, most recently used first.
}

type memoryItem struct {
	key     string
	value   []byte
	expires time.Time
}

func (it *memoryItem) size() int { return len(it.key) + len(it.value) + itemOverhead }

// NewMemoryStore returns a MemoryStore that holds at most about maxBytes,
// counting keys, values and an estimated overhead. Zero or less means 64 MiB.
func NewMemoryStore(maxBytes int) *MemoryStore {
	if maxBytes <= 0 {
		maxBytes = defaultStoreBytes
	}
	return &MemoryStore{max: maxBytes, items: make(map[string]*list.Element), lru: list.New()}
}

// Get implements Store.
func (s *MemoryStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	el, ok := s.items[key]
	if !ok {
		return nil, false, nil
	}
	it := el.Value.(*memoryItem)
	if !time.Now().Before(it.expires) {
		s.remove(el)
		return nil, false, nil
	}
	s.lru.MoveToFront(el)
	return it.value, true, nil
}

// Set implements Store. It returns an error if the item alone exceeds the limit.
func (s *MemoryStore) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	it := &memoryItem{key: key, value: value, expires: time.Now().Add(ttl)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if el, ok := s.items[key]; ok {
		s.remove(el)
	}
	if it.size() > s.max {
		return fmt.Errorf("httpcache: item of %d bytes exceeds the store limit of %d", it.size(), s.max)
	}
	for s.size+it.size() > s.max {
		s.remove(s.lru.Back())
	}
	s.items[key] = s.lru.PushFront(it)
	s.size += it.size()
	return nil
}

func (s *MemoryStore) remove(el *list.Element) {
	it := s.lru.Remove(el).(*memoryItem)
	delete(s.items, it.key)
	s.size -= it.size()
}
