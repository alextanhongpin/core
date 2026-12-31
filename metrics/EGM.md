# metrics

## Overview

Go module for measuring HTTP services. It offers Prometheus collectors with a middleware, an expvar request counter, and a tracker that keeps daily request statistics in Redis. See [README.md](./README.md) for the collectors, their labels and setup.

## Interface

- Collectors: `InFlightGauge`, `RequestDuration`, `ResponseSize` and `RED`. [metrics.go:InFlightGauge] [metrics.go:RequestDuration] [metrics.go:ResponseSize] [metrics.go:RED]
- `RequestDurationHandler(version, next)` updates the three HTTP collectors. [metrics.go:RequestDurationHandler]
- `NewRED(service, action)` times one operation; use `Fail` or `SetStatus`, then `Done`. [metrics.go:NewRED] [metrics.go:REDTracker.Fail] [metrics.go:REDTracker.SetStatus] [metrics.go:REDTracker.Done]
- `CounterHandler(h)` counts requests in the expvar maps `RequestsTotal` and `StatusTotal`. [handlers.go:CounterHandler] [handlers.go:RequestsTotal] [handlers.go:StatusTotal]
- `NewTracker(name, client)` creates a Redis `Tracker` with `Record` and `Stats`. [tracker.go:NewTracker] [tracker.go:Tracker.Record] [tracker.go:Tracker.Stats]
- `TrackerHandler` records each request; `TrackerStatsHandler` prints the statistics, with an optional `at=YYYY-MM-DD` query parameter. [handlers.go:TrackerHandler] [handlers.go:TrackerStatsHandler]
- Subdirectory: [cmd](./cmd/EGM.md), a runnable example server. [cmd/main.go:main]

## Invariants

- The Prometheus collectors are not registered; the caller must register the ones it uses. [metrics.go:RequestDuration]
- The `path` label is the route pattern, never the raw URL path, so label values stay bounded. [metrics.go:RequestDurationHandler] [metrics.go:routePath]
- `RequestDurationHandler` records a panic in the wrapped handler as status 500 and lets it continue to the caller. `CounterHandler` and `TrackerHandler` record nothing then. [handlers.go:CounterHandler] [handlers.go:TrackerHandler] [metrics.go:RequestDurationHandler]
- A `REDTracker` is not safe for concurrent use, and `Done` must be called exactly once. [metrics.go:REDTracker]
- `NewTracker` panics when the Redis client is nil. Redis needs the RedisBloom module. [tracker.go:NewTracker] [tracker.go:Tracker]
- `Stats` covers only the all-time top 10 paths, and only those with requests on the chosen day. [tracker.go:topK] [tracker.go:Tracker.Stats]

## Side Effects

- Importing the package publishes the expvar maps `status_total` and `requests_total`. [handlers.go:StatusTotal] [handlers.go:RequestsTotal]
- The middlewares and `REDTracker.Done` update process-wide collectors or counters. [metrics.go:RequestDurationHandler] [metrics.go:REDTracker.Done] [handlers.go:CounterHandler]
- `Tracker.Record` writes to Redis. Keys start with the tracker name, are created on first use and never expire. [tracker.go:Tracker.Record] [tracker.go:createOnMissing]
- `TrackerHandler` writes to Redis after the wrapped handler returns, before the request ends. Failures are logged, not sent to the client. [handlers.go:TrackerHandler]
- `TrackerStatsHandler` reads from Redis. It logs a failure to `slog.Default` and answers a generic 500; a malformed `at` gives 400. [handlers.go:TrackerStatsHandler]

## Verification

- Run: `go test ./...` from `metrics/` (tracker tests need Redis Stack, through `REDIS_ADDR` or docker, and are skipped otherwise)
