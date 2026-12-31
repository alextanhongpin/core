# cache

Typed key/value storage on Redis or local disk behind one interface.

**Use it when** you want a small, typed cache API over Redis or a local
directory, or to memoize function results on disk.

**Use something else when** you need an in-memory LRU (use a dedicated
library), a single fill across processes
([singleflight](../singleflight/)), a lease ([lock](../lock/)) or idempotency
keys ([idempotent](../idempotent/)).

```sh
go get github.com/alextanhongpin/core/dsync/cache
```

**Requirements:** Go 1.27+ (from `go.mod`). **Redis 8.4+** for
`Redis.CompareAndSwap` and `Redis.CompareAndDelete` (`SET IFDEQ`, `DELEX`), 7.0+ for
`LoadOrStore` and `LoadOrCreate` (`SET NX GET`), and 6.2+ for `LoadAndDelete` (`GETDEL`).
`FS` needs no Redis. Full reference: [pkg.go.dev](https://pkg.go.dev/github.com/alextanhongpin/core/dsync/cache).

## Quick start

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/alextanhongpin/core/dsync/cache"
	"github.com/redis/go-redis/v9"
)

type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func main() {
	ctx := context.Background()

	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"}) // your Redis address
	defer client.Close() // you own the client; the cache never closes it

	// A typed cache over Redis. Values are stored as JSON.
	users, err := cache.New[User](cache.Config{Storage: cache.MustNewRedis(client)})
	if err != nil {
		log.Fatal(err)
	}

	if err := users.Store(ctx, "user:1", User{ID: 1, Name: "Ada"}, time.Hour); err != nil {
		log.Fatal(err)
	}
	u, err := users.Load(ctx, "user:1")
	if errors.Is(err, cache.ErrNotExist) {
		fmt.Println("cache miss")
	} else if err != nil {
		log.Fatal(err)
	}
	fmt.Println(u.Name)
}
```

It prints `Ada`. The key stays in Redis for an hour.

## API

TTL rule for every store/create call: `ttl > 0` expires the key after `ttl`;
`ttl <= 0` stores it with no expiry. (Exception: `Expire` with `ttl <= 0`
deletes the key.) Keys are used exactly as you pass them; add your own prefix.

### Storages and the typed cache

```go
func NewRedis(client *redis.Client) (*Redis, error) // one atomic Redis command per call
func NewFS(dir string) (*FS, error)                 // one file per key in dir
func New[T any](cfg Config) (*Cache[T], error)      // typed values on any Storage[[]byte]
// MustNewRedis, MustNew[T] have the same parameters and panic instead of returning an error.
```

`*Redis` and `*FS` implement `Storage[[]byte]`; `*Cache[T]` implements
`Storage[T]`. The methods (shown for `Storage[T]`):

```go
Load(ctx context.Context, key string) (T, error)                                   // ErrNotExist on miss
Store(ctx context.Context, key string, value T, ttl time.Duration) error
StoreOnce(ctx context.Context, key string, value T, ttl time.Duration) error        // ErrExists if set
LoadOrStore(ctx context.Context, key string, value T, ttl time.Duration) (curr T, loaded bool, err error)
LoadOrCreate(ctx context.Context, key string,
	fn func(ctx context.Context, key string) (T, time.Duration, error)) (curr T, loaded bool, err error)
LoadAndDelete(ctx context.Context, key string) (T, error)
CompareAndSwap(ctx context.Context, key string, old, value T, ttl time.Duration) error // ErrNotExist if missing or != old
CompareAndDelete(ctx context.Context, key string, old T) error                         // ErrNotExist if missing or != old
Exists(ctx context.Context, key string) (bool, error)
TTL(ctx context.Context, key string) (time.Duration, error)  // -1 = no expiry, -2 = missing (as time.Duration, like PTTL)
Expire(ctx context.Context, key string, ttl time.Duration) error // ErrNotExist if missing
Delete(ctx context.Context, keys ...string) (int64, error)       // number of keys that existed
Close() error
```

`loaded` is `true` when the value already existed and `false` when this call
stored it. `FS` also has `Size(ctx context.Context) (int, error)`.

### Codecs

`Codec` turns values into bytes. The zero value of each codec is ready to use:

```go
cache.Config{Storage: s}                               // JSON (default when Codec is nil)
cache.Config{Storage: s, Codec: cache.JSONCodec{}} // the same, explicitly
cache.Config{Storage: s, Codec: cache.GobCodec{}}  // Go-only bytes, allows non-string map keys
```

### GoFunc

```go
func GoFunc[K, V any](name string, fn func(context.Context, K) (V, error),
	c Storage[[]byte], codec Codec) func(context.Context, K) (V, error) // nil codec = JSON; never expires
```

`GoFunc` memoizes on disk (or any storage); the key is `name` plus a hash
of the argument's JSON:

```go
fs, err := cache.NewFS("./.cache")
if err != nil {
	log.Fatal(err)
}
defer fs.Close()
square := cache.GoFunc("square", func(ctx context.Context, n int) (int, error) { return n * n, nil }, fs, nil)
v, err := square(ctx, 4) // 16; later calls (and later runs) read it from ./.cache
```

More runnable examples are in [example_test.go](example_test.go).

## Configuration

`cache.Config` (for `New`):

| Field | Type | Default | Meaning |
|---|---|---|---|
| `Storage` | `Storage[[]byte]` | required | `*Redis`, `*FS` or your own. `Cache.Close` closes it. |
| `Codec` | `Codec` | JSON | See [Codecs](#codecs). |

## How it works

### Plain caching

`Cache[T]` encodes the value with the codec and calls the storage. `Redis`
maps each method to a single command (`GET`, `SET`, `SET NX`, `SET NX GET`,
`GETDEL`, `SET IFDEQ`, `DELEX IFDEQ`, `EXISTS`, `PTTL`, `PEXPIRE`, `DEL`), so each call
is atomic.

`LoadOrCreate` on a storage or `Cache` only de-duplicates calls **inside one
process** (via `golang.org/x/sync/singleflight`). If the first caller gives up,
it returns at once, but `create` gets 30 more seconds to finish and store the
value. `create` must therefore not use anything that ends with the request, such
as a transaction. This lets the cache recover when loading is slower than your
callers' deadline. If many different keys can miss at once, also limit
concurrent `create` calls with [`sync/throttle`](../../sync/throttle/). Two processes can both run
`create`; the first `SET NX` wins and the other gets the winner's value. Use
[singleflight](../singleflight/)'s `Cache` when `create` must run once across
processes.

### Local storage

- **FS** stores each entry (expiry and value) in a file named by the SHA-256 of
  the key. Each file is replaced atomically (temp file, fsync, rename), so a
  crash leaves either the old entry or the new one. It does no cross-process
  locking: one `FS` per directory. Files written by v0.3.0 and earlier are
  ignored; delete the directory when upgrading to reclaim the space.
  Only the current user can read the files (0600) and a directory that `NewFS`
  creates (0700); an existing directory keeps its mode.
- Expired entries in FS are removed lazily when they are read.

## Errors

| Error | Returned when | What to do |
|---|---|---|
| `ErrNotExist` | Key missing or expired. Also from `CompareAndSwap`/`CompareAndDelete` when the value doesn't match. | Treat as a cache miss. |
| `ErrExists` | `StoreOnce` on an existing key. | Key is already set; load it or ignore. |
| `ErrClosed` | `FS` used after `Close`. | Bug in your lifecycle code. |

Errors from your callbacks, the codec and Redis are returned unchanged (use
`errors.Is`/`errors.As`). Failed `create` calls are never cached.

## Guarantees and caveats

- **You own the Redis client.** `Redis.Close` and `Cache.Close` on a Redis
  storage do nothing to the client.
- **Close `FS`** to release its directory handle.
- `Cache.CompareAndSwap` compares *encoded bytes*; use a codec that encodes
  equal values identically (JSON does for structs and maps).
- `GoFunc` keys on the `name` you pass: functions that share a storage need
  different names.

## Running the tests

Tests start a throwaway Redis 8.6 container with Docker
([redistest](https://github.com/alextanhongpin/dbtx)), so Docker must be running:

```sh
go vet ./...
go test -race -count=1 ./...
```
