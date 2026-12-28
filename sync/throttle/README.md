# throttle

Bound how many operations run at once, optionally queueing a limited backlog
of callers that wait for a free slot.

**Use it for:** protecting a connection pool, a CPU-heavy task or a downstream
API from too many simultaneous calls.

**Don't use it for:** limiting how often something happens over time
([`ratelimit`](../ratelimit) limits rate, not concurrency), or failing fast
after repeated errors ([`circuitbreaker`](../circuitbreaker); its half-open
state can also be limited with `HalfOpenMaxCalls`). Limits are per process.

## Installation

```sh
go get github.com/alextanhongpin/core/sync/throttle
```

[API reference](https://pkg.go.dev/github.com/alextanhongpin/core/sync/throttle)

## Quick start

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/alextanhongpin/core/sync/throttle"
)

func main() {
	t, err := throttle.New(throttle.Config{
		Limit: 2, BacklogLimit: 1, BacklogTimeout: time.Second,
	})
	if err != nil {
		log.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 1; i <= 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := t.Do(context.Background(), func(ctx context.Context) error {
				time.Sleep(50 * time.Millisecond) // your operation; honor ctx
				return nil
			})
			switch {
			case errors.Is(err, throttle.ErrCapacityExceeded):
				fmt.Println("rejected: running and backlog slots are full")
			case err != nil:
				fmt.Println("error:", err)
			}
		}()
	}
	wg.Wait()
	fmt.Println("done")
}
```

Two of the five calls are admitted immediately, one waits in the backlog, and
two are rejected, so the program prints `rejected: running and backlog slots are full`
twice and then `done`.

## API

```go
type Config struct {
	Limit          int           // max concurrent calls (default 1000)
	BacklogLimit   int           // extra callers allowed to wait; 0 = no queue
	BacklogTimeout time.Duration // max wait for a slot; 0 = do not wait
}
func DefaultConfig() Config // Limit 1000, BacklogLimit 100, BacklogTimeout 500ms
func (Config) WithDefaults() Config
func (Config) Validate() error

func New(cfg Config) (*Throttler, error)
func MustNew(cfg Config) *Throttler // panics on invalid cfg
func (*Throttler) Do(ctx context.Context, fn func(context.Context) error) error

func Func[K, V any](fn func(ctx context.Context, req K) (V, error), t interface {
	Do(context.Context, func(context.Context) error) error
}) func(ctx context.Context, req K) (V, error)

func HTTP(next http.Handler, t interface {
	Do(context.Context, func(context.Context) error) error
}) http.Handler

// Priority load shedding, see below.
type Priority int // Normal (zero value), Critical, Low; has String
type ShedderConfig struct {
	Limit       int // max concurrent calls, required
	NormalLimit int // Normal is rejected from here (default 90% of Limit)
	LowLimit    int // Low is rejected from here (default 50% of Limit)
	OnReject    func(context.Context, Priority) // optional, for metrics
}
func NewShedder(cfg ShedderConfig) (*Shedder, error)
func MustNewShedder(cfg ShedderConfig) *Shedder // panics on invalid cfg
func (*Shedder) Do(ctx context.Context, p Priority, fn func(context.Context) error) error
func ShedHTTP(next http.Handler, s *Shedder, classify func(*http.Request) Priority) http.Handler

var ErrCapacityExceeded, ErrTimeout error
```

## Behavior and guarantees

- **Admission.** `Do` rejects with `ErrCapacityExceeded` when `Limit +
  BacklogLimit` calls are already running or waiting. Otherwise it runs `fn`
  synchronously once a slot is free, or returns `ErrTimeout` if
  `BacklogTimeout` expires first. With the zero `Config` there is no backlog,
  so a busy throttler returns `ErrCapacityExceeded` immediately. With a
  `BacklogLimit` but no `BacklogTimeout`, it returns `ErrTimeout` immediately.
  Use `DefaultConfig` for a queued setup.
- **Cancellation.** An already-canceled `ctx` returns its cause without
  running `fn`. `ctx` ending while waiting returns its cause. `fn` receives the
  original caller context (the timeout covers waiting only, not execution), and
  must honor it itself.
- **Ordering.** Waiters are not served in FIFO order.
- **Concurrency.** Safe for concurrent use; `fn` calls run concurrently up to
  `Limit`. Slots are released when `fn` returns or panics.
- **Errors.** `fn`'s error is returned as is; use `errors.Is` for
  `ErrCapacityExceeded`, `ErrTimeout`, `context.Canceled` and
  `context.DeadlineExceeded`.
- **`Func`.** Put retry outside the throttle, so each attempt takes its own
  permit. With the throttle outside retry, one permit is held through all
  attempts and backoff.
- **`HTTP`.** Requests that are not admitted get 503 with `Retry-After: 1`. A
  request holds its slot until the handler returns, so leave out WebSockets,
  server-sent events and health checks.
- **Sizing.** Set `Limit` to what the protected resource can handle at once.
  Keep the time to work through the queue, `(Limit + BacklogLimit) / throughput`,
  below your clients' timeout. Otherwise, after an overload, the queue holds
  only calls whose clients have given up, and retries keep it full: the service
  stays overloaded after the cause is gone.
- **Limitations.** Limits are per `Throttler` instance, not shared across
  processes. No reentrancy: calling `Do` from inside `fn` on a full throttler
  can deadlock or time out.

## Shedding low-priority requests first

`HTTP` treats all requests alike, so under overload a report can take the slot
that a payment needed. A `Shedder` keeps part of the capacity free for what
matters more:

```go
shedder := throttle.MustNewShedder(throttle.ShedderConfig{Limit: 100})

handler := throttle.ShedHTTP(mux, shedder, func(r *http.Request) throttle.Priority {
	switch {
	case strings.HasPrefix(r.URL.Path, "/payments/"):
		return throttle.Critical
	case strings.HasPrefix(r.URL.Path, "/reports/"):
		return throttle.Low
	default:
		return throttle.Normal
	}
})
```

With `Limit: 100`, `Low` requests are rejected while 50 or more requests of any
priority are running, `Normal` ones from 90, and `Critical` ones from 100.
Rejections are the same 503 as from `HTTP`. Outside HTTP, call
`shedder.Do(ctx, priority, fn)`, which returns `ErrCapacityExceeded`.

**Use it instead of `HTTP`** when one process serves requests of clearly
different importance. **Stay with `HTTP`** when they matter equally, or when
short bursts should wait: a `Shedder` has no queue and decides at once.

- **Do not trust a client header by itself** to classify requests, or any client
  can claim to be `Critical`. Use the route or an authenticated identity.
- **Keep `Critical` rare.** Critical requests may fill every slot, and then
  nothing else is served.
- **Set `Limit` near the real capacity.** Too high, and the process is
  overloaded before anything is shed. Too low, and `Low` requests are rejected
  in normal operation; watch `OnReject`.
- **Small limits.** `NewShedder` returns an error if a priority would get no
  slot. The defaults need a `Limit` of at least 2.
- As with `HTTP`, leave out long-lived requests and health checks.

## Testing

```sh
go vet ./... && go test -race -count=1 ./...
```

