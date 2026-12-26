# sync

## Overview
Concurrency and resilience packages without a shared store. State lives in one process, except that `flock` coordinates processes through a lock file. Each directory is its own Go module and there is no module here, so run `go test ./...` inside a package directory.

See the [README](./README.md) for installation and [Combining packages](./COMBINING.md) for the order in which to nest retry, throttle, rate limit and circuit breaker.

Dependencies between packages: `dataloader` uses `cache` and `pipeline`; `promise` uses `cache`; `retry` uses `backoff`; `snapshot` uses `broadcast`. They resolve to released versions, so a local change in one package does not reach the others without a Go workspace.

## Subdirectories & Boundaries
- backoff: [backoff/EGM.md](./backoff/EGM.md) - Delay policies (constant, linear, jittered exponential) that only calculate durations.
- broadcast: [broadcast/EGM.md](./broadcast/EGM.md) - In-process fan-out of values to subscribers, in order and with backpressure.
- cache: [cache/EGM.md](./cache/EGM.md) - Concurrent cache that holds values by weak reference and creates them on a miss.
- circuitbreaker: [circuitbreaker/EGM.md](./circuitbreaker/EGM.md) - In-process circuit breaker with function and HTTP transport adapters.
- dataloader: [dataloader/EGM.md](./dataloader/EGM.md) - Batches concurrent key lookups and shares results between callers.
- flock: [flock/EGM.md](./flock/EGM.md) - Generates a file once across processes with an advisory file lock (Unix only).
- goroutine: [goroutine/EGM.md](./goroutine/EGM.md) - Owns one cancelable background function that can be restarted and waited for.
- lock: [lock/EGM.md](./lock/EGM.md) - Blocking and nonblocking locks by string key, within one process.
- pipeline: [pipeline/EGM.md](./pipeline/EGM.md) - Typed channel stages: sources, transformations, flow control and sinks.
- promise: [promise/EGM.md](./promise/EGM.md) - Typed asynchronous results with manual settlement, cancellation and combinators.
- ratelimit: [ratelimit/EGM.md](./ratelimit/EGM.md) - In-process rate limits per key (fixed window and GCRA) with function and HTTP adapters.
- retry: [retry/EGM.md](./retry/EGM.md) - Retries operations and HTTP requests with backoff and a shared retry budget.
- snapshot: [snapshot/EGM.md](./snapshot/EGM.md) - Notifies subscribers when enough changes and enough time have accumulated.
- throttle: [throttle/EGM.md](./throttle/EGM.md) - Limits concurrent calls, with a bounded queue or priority-based shedding.
