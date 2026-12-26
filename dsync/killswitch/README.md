# killswitch

Turn a feature or a route off on every replica through Redis, without a deploy.

**Use it when** operators need to stop something quickly during an incident, for example checkout, a costly report or a call to a broken partner.
**Don't use it when** you need gradual rollouts or per-user rules (use a feature flag service), or when calls should stop automatically on failures (use [`circuitbreaker`](../circuitbreaker/)).

## Install

Requirements: **Go 1.25.6+** (from `go.mod`). Only `HSET`, `HDEL` and `HGETALL` are used, which exist since **Redis 2.0**, so the minimum is whatever go-redis v9 supports. The tests run on Redis 8.10.

```sh
go get github.com/alextanhongpin/core/dsync/killswitch
```

## Quick start

```go
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/alextanhongpin/core/dsync/killswitch"
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx := context.Background()
	client := redis.NewClient(&redis.Options{
		Addr:                  "localhost:6379", // your Redis address
		ContextTimeoutEnabled: true,             // see Timeout below
	})
	defer client.Close()

	switches, err := killswitch.New(client, killswitch.Config{Key: "killswitch:shop"})
	if err != nil {
		log.Fatal(err)
	}

	// Know the state before the first request. You decide if a failure is fatal.
	if err := switches.Load(ctx); err != nil {
		log.Printf("starting with everything on: %v", err)
	}
	go switches.Run(ctx) // refreshes until ctx is done

	checkout := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("paid\n"))
	})
	http.Handle("POST /checkout", switches.Middleware("checkout")(checkout))
	log.Fatal(http.ListenAndServe(":8080", nil))
}
```

While `checkout` is off, clients get `503 Service Unavailable` with `Retry-After: 30`. The reason is never sent to them.

Outside HTTP, use `Check`:

```go
if err := switches.Check("send-email"); err != nil {
	return err // errors.Is(err, killswitch.ErrOff)
}
```

A runnable version is `Example` in `example_test.go`.

## Operating the switches

From Go, for example in an admin endpoint (put it behind authentication):

```go
err := switches.TurnOff(ctx, "checkout", "INC-42: double charges")
err = switches.TurnOn(ctx, "checkout")
off := switches.All() // map of name to reason, as this process sees it
```

Or with `redis-cli`, using your `Config.Key`:

```sh
redis-cli HSET killswitch:shop checkout "INC-42: double charges"  # off
redis-cli HDEL killswitch:shop checkout                           # on
redis-cli HGETALL killswitch:shop                                 # everything that is off
```

A field that is **present means off, whatever its value**: `HSET killswitch:shop checkout on` turns checkout *off*. Names are not registered anywhere, so a misspelled name is accepted and does nothing.

## API

```go
func New(client redis.UniversalClient, cfg Config) (*Switches, error)
func MustNew(client redis.UniversalClient, cfg Config) *Switches // panics on error

func (*Switches) Load(ctx context.Context) error // refresh once
func (*Switches) Run(ctx context.Context)        // refresh until ctx is done; blocks

func (*Switches) TurnOff(ctx context.Context, name, reason string) error
func (*Switches) TurnOn(ctx context.Context, name string) error

// From memory; these never wait for Redis.
func (*Switches) IsOff(name string) bool
func (*Switches) Check(name string) error // ErrOff
func (*Switches) All() map[string]string
func (*Switches) Middleware(name string) func(http.Handler) http.Handler // panics if name is empty

var ErrOff, ErrEmptyName error
```

| `Config` field | Default | Meaning |
|---|---|---|
| `Key` | `"killswitch"` | The Redis hash. Services with the same key share their switches |
| `Interval` | `5s` | Longest pause between refreshes. Each pause is up to 20% shorter at random, so replicas spread out |
| `Timeout` | `1s` | Limit for each Redis call. Set `ContextTimeoutEnabled: true` in `redis.Options`: without it go-redis ignores the deadline while waiting for a reply and uses `ReadTimeout` (3s by default) and its retries |
| `RetryAfter` | `30s` | `Retry-After` header, rounded up to whole seconds |
| `OnError` | logs with `slog` | Called by `Run` with every failed refresh |

## How it works

Each process keeps a copy of the hash in memory and replaces it with one `HGETALL` per refresh. There is no pub/sub: its messages are lost while a subscriber is disconnected, so polling would be needed anyway.

| Situation | Result |
|---|---|
| Changed in this process | In effect when `TurnOff` / `TurnOn` returns |
| Changed elsewhere | In effect after the next refresh: at most `Interval` plus the time of the Redis call |
| Redis is down | The last known state stays; `Run` reports the error and keeps trying |
| Redis is down when the process starts | **Everything is on**, until the first refresh that succeeds. `Load` returns the error |
| `TurnOff` / `TurnOn` returns an error | Not in effect here. It may still have reached Redis, for example after a timeout; call it again |

`Load`, `TurnOff`, `TurnOn` and the refreshes in `Run` take turns within a process, so a slow refresh can't overwrite a newer change with older state. A change may therefore wait for the refresh in progress.

## Caveats

- Without `Run`, a process only sees its own changes and explicit `Load` calls.
- If the hash is lost, everything is on again. Use a Redis with persistence, and no `allkeys-*` eviction policy.
- Read from the primary. A client that reads from replicas (such as `ReadOnly` on a cluster client) can briefly see an older state and undo a change locally until a later refresh.
- Switches don't expire. Expiry of single hash fields needs Redis 7.4.
- Requests that are already in the handler are not interrupted.

## Running the tests

The tests start Redis containers with Docker (via `dockertest`):

```sh
go test -race ./...
```
