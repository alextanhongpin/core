# dsync

## Overview
Go packages that coordinate work across processes through Redis. Each directory is its own Go module; there is no `go.mod` here. Callers own the Redis client, and the packages never close it. See the hand-written [README](./README.md) for choosing a package, and [Combining packages](../sync/COMBINING.md) for nesting them.

Inside this tree, only `singleflight` depends on another package: it takes its leases from `lock`. `ratelimit` and `circuitbreaker` keep their logic in Redis Functions, so their `Setup` must run at startup.

## Subdirectories & Boundaries
- cache: [cache](./cache/EGM.md) - Typed key/value storage over Redis or local files behind one Storage interface.
- channel: [channel](./channel/EGM.md) - Broadcast log on Redis streams where each reader keeps its own cursor.
- circuitbreaker: [circuitbreaker](./circuitbreaker/EGM.md) - Circuit breaker whose state is shared by all replicas through Redis Functions.
- idempotent: [idempotent](./idempotent/EGM.md) - Runs a function or HTTP handler once per idempotency key and replays the stored result.
- killswitch: [killswitch](./killswitch/EGM.md) - Turns features and routes off on every replica through one Redis hash, polled into memory.
- lock: [lock](./lock/EGM.md) - Runs a function while holding a renewable Redis lease on a key.
- ratelimit: [ratelimit](./ratelimit/EGM.md) - Rate limiters shared by all replicas (fixed window and GCRA), with HTTP middleware.
- singleflight: [singleflight](./singleflight/EGM.md) - Runs one call per key across processes, and a read-through cache that fills once.

## Verification
- Run `go test ./...` in each package directory. Needs Docker: tests start a Redis container.
