# idempotent

Run a function **once per idempotency key** and replay its stored response to every retry, using Redis.

Use it when the same request can arrive more than once and running it twice would be harmful:

- HTTP APIs that accept an `Idempotency-Key` header (payments, orders, sign-ups). See [HTTP middleware](#http-middleware).
- Queue consumers that may receive the same message twice.

Don't use it for:

- Caching reads. Use a cache.
- Strict exactly-once side effects. The function can run again after a crash, after Redis loses data, or once `KeepTTL` has passed (see [Caveats](#guarantees--caveats)).
- Mutual exclusion without storing a result. Use a lock.

```sh
go get github.com/alextanhongpin/core/dsync/idempotent
```

Requirements: **Go 1.27+** (the constructors are generic methods) and **Redis 8.4+** (the package uses `SET ... IFDEQ` and `DELEX`). API reference: [pkg.go.dev](https://pkg.go.dev/github.com/alextanhongpin/core/dsync/idempotent).

## Quick start

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/alextanhongpin/core/dsync/idempotent"
	"github.com/redis/go-redis/v9"
)

type ChargeRequest struct {
	AccountID string `json:"account_id"`
	Cents     int64  `json:"cents"`
}

type Receipt struct {
	ID string `json:"id"`
}

func main() {
	ctx := context.Background()

	rdb := redis.NewClient(&redis.Options{
		Addr: "localhost:6379", // your Redis address (8.4+)
	})
	defer rdb.Close()

	// One Idempotent per process. It is safe for concurrent use.
	idem, err := idempotent.NewWithRedis(rdb)
	if err != nil {
		log.Fatal(err)
	}

	// Wrap the function that must not run twice.
	// The zero HandlerConfig uses the defaults (LockTTL=10s, KeepTTL=24h).
	charge, err := idem.HandlerFunc(func(ctx context.Context, req ChargeRequest) (Receipt, error) {
		fmt.Println("charging", req.AccountID, req.Cents)
		return Receipt{ID: "rcpt-123"}, nil
	}, idempotent.HandlerConfig{})
	if err != nil {
		log.Fatal(err)
	}

	// Put the tenant and the operation in the key, then the client-supplied key.
	key := "tenant-1:charge:" + "client-key-abc"
	req := ChargeRequest{AccountID: "acc-1", Cents: 500}

	for range 2 {
		receipt, shared, err := charge.Do(ctx, key, req)
		switch {
		case errors.Is(err, idempotent.ErrRequestMismatch):
			log.Fatal("key reused with a different request")
		case errors.Is(err, idempotent.ErrRequestInFlight):
			log.Fatal("still running elsewhere, retry later")
		case err != nil:
			log.Fatal(err)
		}
		// The first call prints "charging" and shared=false.
		// The second call returns the stored receipt with shared=true.
		fmt.Println(receipt.ID, "shared:", shared)
	}
}
```

First run prints:

```
charging acc-1 500
rcpt-123 shared: false
rcpt-123 shared: true
```

The result is stored in Redis, so it survives restarts for `KeepTTL` (24h by default). Running the program again within that window prints `rcpt-123 shared: true` twice and never prints `charging`. Use a new key (or `DEL` it in Redis) to run `fn` again.

## API

```go
// Constructors. One *Idempotent per process; safe for concurrent use.
func NewWithRedis(client *redis.Client) (*Idempotent, error)
func New(client Store) (*Idempotent, error)          // custom backend, e.g. a test fake
func MustNewWithRedis(client *redis.Client) *Idempotent
func MustNew(client Store) *Idempotent

// Handler constructors are generic METHODS on *Idempotent (not package functions).
// K and V are inferred from the argument. The Must variants panic on error.
func (*Idempotent) HandlerFunc[K, V any](fn HandlerFunc[K, V], cfg HandlerConfig) (Handler[K, V], error)
func (*Idempotent) Handler[K, V any](fn Task[K, V], cfg HandlerConfig) (Handler[K, V], error)
func (*Idempotent) MustHandlerFunc[K, V any](fn HandlerFunc[K, V], cfg HandlerConfig) Handler[K, V]
func (*Idempotent) MustHandler[K, V any](fn Task[K, V], cfg HandlerConfig) Handler[K, V]

// What you pass in.
type HandlerFunc[K, V any] func(ctx context.Context, req K) (V, error) // implements Task
type Task[K, V any] interface {
	Do(ctx context.Context, req K) (V, error)
}

// What you get back. shared is true when res was replayed from Redis.
type Handler[K, V any] interface {
	Do(ctx context.Context, key string, req K) (res V, shared bool, err error)
}

// net/http middleware for the Idempotency-Key header.
func NewMiddleware(cfg MiddlewareConfig) (func(http.Handler) http.Handler, error)
func MustNewMiddleware(cfg MiddlewareConfig) func(http.Handler) http.Handler

// Config helpers (the constructors already apply both).
func DefaultConfig() HandlerConfig
func (HandlerConfig) WithDefaults() HandlerConfig
func (HandlerConfig) Validate() error

// Redis Store implementation used by NewWithRedis.
func NewClient(client *redis.Client) *Client
type Store interface {
	CompareAndDelete(ctx context.Context, key, oldValue string) error
	CompareAndSwap(ctx context.Context, key string, oldValue, newValue string, ttl time.Duration) error
	LoadOrStore(ctx context.Context, key string, value string, ttl time.Duration) (curr string, loaded bool, err error)
}
```

`Handler` and `HandlerFunc` are both type names and method names. Call the method on your `*Idempotent` value; the package-level `idempotent.Handler` is the interface type. Wrapping a struct that implements `Task`:

```go
type chargeTask struct{ /* dependencies */ }

func (t *chargeTask) Do(ctx context.Context, req ChargeRequest) (Receipt, error) {
	return Receipt{ID: "rcpt-123"}, nil
}

charge, err := idem.Handler(&chargeTask{}, idempotent.HandlerConfig{}) // Handler[ChargeRequest, Receipt]
```

## How it works

Each key is one Redis string that holds a JSON document. The document is either **in flight** or **done**:

```
in flight: {"done":false, "token":"<uuid v7>", "request":{...}, "response":<zero>}   TTL = LockTTL
done:      {"done":true,  "token":"<uuid v7>", "request":{...}, "response":{...}}    TTL = KeepTTL
```

What `Do(ctx, key, req)` does:

```
          same-process callers for this key queue up here (one at a time)
                                   │
              SET key <in-flight> NX GET PX LockTTL
                 │                                  │
           key was absent                     key existed
                 │                                  │
     run fn(ctx, req)                  ┌────────────┼─────────────────┐
     renew TTL every 0.7×LockTTL       │            │                 │
                 │                   in flight   done, same req   done, other req
        ┌────────┴────────┐            │            │                 │
     fn ok             fn error      ErrRequest   (stored response,  ErrRequest
        │              or panic      InFlight      shared=true)      Mismatch
  swap in-flight       delete key
  for done entry       (so a retry
  (TTL = KeepTTL)       can run fn)
```

Details:

- **Ownership check.** Renewing, committing and deleting are compare-and-set operations (`SET IFDEQ` / `DELEX IFDEQ`) that only succeed while the key still holds *this* caller's in-flight document. The document includes a random token, so two in-flight documents never look the same. If the check fails, the caller has lost the key, and it gets `ErrLockConflict` instead of overwriting someone else's entry.
- **Lease renewal.** While `fn` runs, a background goroutine renews the in-flight TTL every 70% of `LockTTL`. So `fn` may run longer than `LockTTL`; `LockTTL` only limits how long a crashed process can block the key. A failed renewal is retried until the lease expires. If the lease is lost or expires, `fn`'s context is canceled.
- **Storing the result.** If `fn` succeeds, its result is always committed, even if a renewal failed. A failed commit is retried for up to 5 seconds. If it still can't be confirmed, `Do` returns the error and leaves the key to expire after `LockTTL`, because the result may have been stored.
- **Same process: callers wait.** Callers for the same key in one process take turns. The second caller waits for the first one to finish, then reads the stored result. A caller whose context is canceled stops waiting.
- **Other processes: no waiting.** A caller in another process that finds an in-flight entry gets `ErrRequestInFlight` straight away.
- **Comparing requests.** The incoming request is encoded with `encoding/json`, and the bytes are compared with the stored request bytes.
- **Caller cancellation.** If the caller's context is canceled while `fn` is still running, the lease is still renewed until `fn` returns. If `fn` then succeeds, its result is stored and returned, so a retry does not repeat the side effect. If `fn` returns an error, the key is deleted.
- **Keys.** Keys are used exactly as given (no prefix is added), so namespace them yourself, e.g. `"<tenant>:<operation>:<client key>"`.

## HTTP middleware

`NewMiddleware` does all of this for `net/http` handlers, using the `Idempotency-Key` header:

```go
idempotency, err := idempotent.NewMiddleware(idempotent.MiddlewareConfig{
	Idempotent: idem,
	// Required. Return the authenticated user or tenant, never client input.
	Scope: func(r *http.Request) (string, error) {
		return userIDFromContext(r.Context()) // set by your authentication middleware
	},
	OnError: func(r *http.Request, err error) { slog.ErrorContext(r.Context(), "idempotency", "err", err) },
})
if err != nil {
	log.Fatal(err)
}
mux.Handle("POST /charges", authenticate(idempotency(chargeHandler)))
```

Apply it once per route, inside authentication. Rate limiting and throttling go outside it.

| Situation | Response |
|-----------|----------|
| First request with a key | Runs the handler, stores the response, then sends it. |
| Same request again | The stored status, body and headers, plus `Idempotent-Replayed: true`. |
| Same key, first request still running | `409` with `Retry-After`, also within one process. This is checked before the next row. |
| Same key, different method, path, query or body | `422`. Another method or path does not even share the key: it runs as a new request. |
| Key missing (unless `AllowMissingKey`), empty, repeated or over 255 bytes | `400` |
| Body over `MaxBodyBytes` | `413` |
| `Scope` returns an error or `""` | `500` |
| Redis fails before the handler runs | `503`; the handler does not run. A retry may get `409` until `LockTTL` has passed. |
| The handler writes no response before its context ends | `503`; nothing is stored, so a retry runs the handler again. |
| Same request again, but its response was over `MaxResponseBytes` | `410`; the handler does not run again. |

| Field | Default | Meaning |
|-------|---------|---------|
| `Idempotent`, `Scope` | required | Keys are separated by scope, method and path. Add the service name, host or stripped path prefix to the scope if those differ too, e.g. when services share one Redis. |
| `AllowMissingKey` | `false` | Run requests without the header unprotected, instead of `400`. |
| `Methods` | `POST`, `PATCH` | Other methods pass through. |
| `LockTTL`, `KeepTTL` | `10s`, `24h` | See [Configuration](#configuration). |
| `MaxBodyBytes`, `MaxResponseBytes` | 1 MiB | The request limit rejects. The response limit only affects what is stored. |
| `OnError` | none | Called for `Scope` and Redis failures, `ErrResponseNotStored` and `ErrResponseTooLarge`. |

- **Which responses are stored.** All except `5xx`, `401`, `403`, `408`, `409`, `423`, `425` and `429`; after those, a retry runs the handler again. Other `4xx` are final: a declined card (`402`) or invalid request needs a new key.
- **Which headers are replayed.** Only `Cache-Control`, `Content-Disposition`, `Content-Encoding`, `Content-Language`, `Content-Location`, `Content-Type`, `ETag`, `Last-Modified`, `Link` and `Location`. Never `Set-Cookie`. Put anything else that a retry needs in the body.
- **What is in Redis.** Hashes of the key and request, and the response body in plain form.
- **Client disconnects.** The handler's context is not canceled, so a payment is not cut off halfway and its outcome is stored for the retry. The request context's deadline still applies, and the context is canceled if the lease is lost.
- **No streaming.** Requests and responses are buffered. `http.Flusher`, `http.Hijacker` and `http.ResponseController` do not work.
- **Redis timeouts** come from your Redis client. If Redis fails while the handler runs, the response is delayed by about 5 seconds of retries (plus the client's own timeouts).

### When the handler can still run twice

The middleware makes duplicates rare, not impossible. A retry runs the handler again if the first run had side effects and then:

- answered with a status that is not stored, or panicked;
- wrote no response before its deadline passed or the lease was lost;
- finished, but the response could not be stored (`ErrResponseNotStored`). The client still gets the real response. A retry gets `409` until `LockTTL` has passed and then runs the handler, or runs it at once if the key was lost;
- was cut off by a crash. A retry can run after `LockTTL`.

It also runs again after `KeepTTL`, or if Redis loses the key. If Redis is unreachable for longer than `LockTTL` while the handler runs, a retry can even overlap with it if the handler ignores its context. So pass the key on to your payment provider, or protect the write with a unique constraint.

## Configuration

`HandlerConfig` is passed when you create a handler. Fields left at zero use the default.

| Field     | Default | Meaning |
|-----------|---------|---------|
| `LockTTL` | `10s`   | TTL of the in-flight entry. It is renewed every `0.7 × LockTTL` while `fn` runs, so it only limits how long a crashed process blocks the key. Minimum `1ms`. |
| `KeepTTL` | `24h`   | How long the completed response is stored and replayed. After it expires, the same key runs `fn` again. Minimum `1ms`. |

`DefaultConfig()` returns the defaults. `WithDefaults()` fills in zero fields, and `Validate()` checks the minimums. The constructors call both for you.

## Errors

| Error | Meaning | What to do (HTTP) |
|-------|---------|-------------------|
| `ErrEmptyKey` | `key` was `""`. | `400 Bad Request`: the idempotency key is missing. |
| `ErrRequestMismatch` | The key already has a stored result, but it was produced by a different request. | `422 Unprocessable Entity`: the client reused a key with a different body. |
| `ErrRequestInFlight` | Another process is still running `fn` for this key. | `409 Conflict` (or `429` with `Retry-After`): retry later. |
| `ErrLockConflict` | This caller lost the key while `fn` ran: a lease renewal or the final commit found the entry expired or replaced (e.g. something deleted or overwrote the key, or it expired because Redis stalled past `LockTTL`; to reproduce, `DEL` the key while `fn` runs). Network errors during renewal are retried and only lead to this error once the lease expires. `fn`'s context is canceled and nothing is stored, but `fn`'s side effect may already have happened. | `500` or `503`; a retry may run `fn` again. Raise `LockTTL` if this happens often. |
| errors from `fn` | Passed through (wrapped, so use `errors.Is`/`errors.As`). Nothing is stored, so a retry runs `fn` again. | Your own mapping. |
| `context.Canceled` / `DeadlineExceeded` | The caller's context ended before `fn` started or while it was waiting its turn. | Usually nothing to do. |
| Redis / JSON errors | Wrapped and returned. If the message starts with `storing completed response`, `fn` succeeded but its result may not be stored. | `500`. |

`ErrFunctionExecutionFailed` is deprecated and never returned.

## Guarantees & caveats

- **At most once while the result is stored, not exactly once.** `fn` can run again if: the process crashes mid-run (after `LockTTL`), Redis stays unreachable past the lease, Redis loses the key (failover, eviction, restart without persistence), or `KeepTTL` expires. If a duplicate is unacceptable, make the side effect itself idempotent too (for example, send the key to your payment provider).
- **Errors are not stored.** Only successful results are kept, so a failed request can be retried with the same key.
- **JSON round-trip.** Requests and responses are stored as JSON. Unexported fields are dropped, and a response of type `any` comes back as `map[string]any` / `float64`. Use concrete, JSON-friendly types.
- **Request comparison is byte-for-byte JSON.** Differences that JSON drops are ignored: fields tagged `json:"-"`, and invalid UTF-8 bytes, which all become U+FFFD. Field order follows the struct definition, and map keys are sorted. If you change a request type's fields or JSON tags, requests that already have stored results will report `ErrRequestMismatch` until `KeepTTL` passes.
- **In-flight entries are not checked for a mismatch.** A different request that arrives while the first one is still running gets `ErrRequestInFlight`, not `ErrRequestMismatch`.
- **Don't call the same key from inside `fn`.** It deadlocks on the per-key queue. Calls for different keys are fine.
- **Make `fn` respect `ctx`.** Its context is canceled when the caller cancels or the lease is lost.
- **Panics** in `fn` delete the in-flight entry and then propagate to the caller.
- **Single Redis primary.** `NewWithRedis` takes a `*redis.Client`. Behaviour across replica failover follows Redis's own (asynchronous) replication.
- After `fn` returns, committing the result and deleting the key each use their own 5-second timeout, separate from the caller's context, so cleanup still runs after the caller cancels.

## Testing

Tests start a throwaway Redis in Docker (via `dockertest`), so you need a running Docker daemon:

```sh
cd dsync/idempotent
go test -race ./...
```

For unit tests that should not need Redis, pass your own `idempotent.Store` implementation to `idempotent.New`.
