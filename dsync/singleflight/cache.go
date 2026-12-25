package singleflight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/alextanhongpin/core/dsync/lock"
	redis "github.com/redis/go-redis/v9"
)

// CacheConfig configures a Cache. Zero fields select the defaults.
type CacheConfig struct {
	// LockTTL, WaitTTL and PollInterval have the same meaning and defaults as
	// in Config: 10s, 10s and 10ms.
	LockTTL, WaitTTL, PollInterval time.Duration
	// Suffix is appended to the cache key ("<key>:<suffix>") to name the fill
	// lease, so the lease never collides with the cached value. Default "fetch".
	Suffix string
}

// WithDefaults returns c with zero fields replaced by their defaults.
func (c CacheConfig) WithDefaults() CacheConfig {
	g := (Config{LockTTL: c.LockTTL, WaitTTL: c.WaitTTL, PollInterval: c.PollInterval}).WithDefaults()
	c.LockTTL, c.WaitTTL, c.PollInterval = g.LockTTL, g.WaitTTL, g.PollInterval
	if c.Suffix == "" {
		c.Suffix = "fetch"
	}
	return c
}

// Validate reports whether the durations are valid; see Config.Validate.
func (c CacheConfig) Validate() error {
	return (Config{LockTTL: c.LockTTL, WaitTTL: c.WaitTTL, PollInterval: c.PollInterval}).Validate()
}

// Cache is a read-through cache stored in Redis as JSON. On a miss, exactly one
// caller across all processes runs the getter and stores the result; the others
// wait and then read it. It is safe for concurrent use. Construct it with
// NewCache.
type Cache[T any] struct {
	client *redis.Client
	group  *Group
	cfg    CacheConfig
}

// NewCache returns a Cache for values of type T stored through client. The
// caller keeps ownership of client. Closing it while a fill whose caller gave up
// is still running makes that fill fail.
// T must round-trip through encoding/json.
func NewCache[T any](client *redis.Client, cfg CacheConfig) (*Cache[T], error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	g, err := New(client, Config{LockTTL: cfg.LockTTL, WaitTTL: cfg.WaitTTL, PollInterval: cfg.PollInterval})
	if err != nil {
		return nil, err
	}
	return &Cache[T]{client: client, group: g, cfg: cfg}, nil
}

// MustNewCache is like NewCache but panics on error.
func MustNewCache[T any](client *redis.Client, cfg CacheConfig) *Cache[T] {
	c, err := NewCache[T](client, cfg)
	if err != nil {
		panic(err)
	}
	return c
}

// LoadOrStore returns the value cached at key. On a miss it calls getter (in
// one caller only, across all processes), stores the result at key for ttl and
// returns it. A zero ttl stores the value without expiry; a positive ttl must be
// at least one millisecond.
//
// loaded is false only for the one caller whose getter produced and stored the
// value. It is true for every other successful caller: cache hits, local and
// remote waiters that read the value the leader stored, and a leader that found
// the value already stored when it rechecked. On error, loaded is false.
//
// LoadOrStore returns as soon as ctx ends. A getter that is already running then
// gets 30 more seconds to finish and store the value for later callers. Its
// context keeps ctx's values but not its cancellation, so getter must not use
// anything that ends with the request, such as a transaction. A panic in getter
// is re-raised in its caller if that is still waiting.
//
// If the leader's getter fails, callers on the same Cache get its error (unless
// the fill ran out of time after its caller gave up; another caller then takes
// over), while
// callers in other processes find no value and retry the fill, becoming the
// leader themselves if the lease is free. They return redis.Nil only after
// three leaders in other processes in a row finished without storing a value.
// If the fill lease
// was lost before the value was stored, nothing is stored and the error matches
// lock.ErrExpired.
func (c *Cache[T]) LoadOrStore(ctx context.Context, key string, getter func(ctx context.Context) (T, error), ttl time.Duration) (T, bool, error) {
	var zero T
	if key == "" || getter == nil {
		return zero, false, errors.New("singleflight: key and getter are required")
	}
	if ttl < 0 || (ttl > 0 && ttl < time.Millisecond) {
		return zero, false, fmt.Errorf("singleflight: ttl must be 0 (no expiry) or at least 1ms, got %v", ttl)
	}
	t, err := c.load(ctx, key)
	if err == nil {
		return t, true, nil
	}

	if !errors.Is(err, redis.Nil) {
		return t, false, err
	}

	for attempt := 1; ; attempt++ {
		created := false
		did, err := c.group.doFill(ctx, fmt.Sprintf("%s:%s", key, c.cfg.Suffix), func(ctx context.Context) error {
			if _, err := c.load(ctx, key); err == nil {
				return nil
			} else if !errors.Is(err, redis.Nil) {
				return err
			}
			v, err := getter(ctx)
			if err != nil {
				return err
			}

			if err := c.store(ctx, key, v, ttl); err != nil {
				return err
			}
			created = true
			return nil
		})
		if err != nil {
			return zero, false, err
		}

		t, err = c.load(ctx, key)
		if err == nil {
			return t, !did || !created, nil
		}
		// A leader in another process finished without storing a value (its
		// getter failed or it crashed). Try to become the leader ourselves
		// instead of reporting a miss the caller cannot act on.
		if did || !errors.Is(err, redis.Nil) || attempt == remoteFillAttempts {
			return zero, false, err
		}
	}
}

// remoteFillAttempts bounds how many times LoadOrStore waits for leaders in
// other processes that finish without storing a value.
const remoteFillAttempts = 3

func (c *Cache[T]) load(ctx context.Context, key string) (t T, err error) {
	b, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		return t, err
	}

	err = json.Unmarshal(b, &t)
	return t, err
}

// Publication and ownership validation share one Redis command. Both keys must
// belong to the same Redis primary; this is not a Redis Cluster API.
const publishCache = `if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
if tonumber(ARGV[3]) > 0 then redis.call('SET', KEYS[2], ARGV[2], 'PX', ARGV[3]) else redis.call('SET', KEYS[2], ARGV[2]) end
return 1`

func (c *Cache[T]) store(ctx context.Context, key string, v T, ttl time.Duration) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	owned, ok := ctx.Value(leaseContextKey{}).(lease)
	if !ok {
		return errors.New("singleflight: missing cache-fill lease")
	}
	n, err := c.client.Eval(ctx, publishCache, []string{owned.key, key}, owned.token, b, ttl.Milliseconds()).Int64()
	if err != nil {
		return err
	}
	if n != 1 {
		return lock.ErrExpired
	}
	return nil
}
