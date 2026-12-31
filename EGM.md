# core Blueprint

## System Overview
Go libraries for HTTP services, concurrency, Redis coordination, observability, media and typed utilities. Applications import single packages; nothing here is deployed on its own.

The repository holds many independent Go modules, each with its own version tags. The root module is only the documentation overview: it imports none of the libraries.

Each `EGM.md` is a contract for one directory: what it exposes, what must stay true, and what it touches. The hand-written `README.md` files explain how to use the packages. Start with the [README](./README.md), or with the [HTTP reliability guide](./http/RELIABILITY.md) to combine packages in a service.

## Local Interface & Invariants
- Package `core` has documentation and no API. [doc.go:core]

## Subdirectories & System Boundaries
- ab: [ab/EGM.md](./ab/EGM.md) - A/B rollouts, conversion tests, weighted experiments and multi-armed bandits, held in memory.
- codec: [codec/EGM.md](./codec/EGM.md) - Encoding and decoding: YAML with includes and merges.
- config: [config/EGM.md](./config/EGM.md) - Loads settings from YAML files for each environment and from environment variables, and checks them.
- crypto: [crypto/EGM.md](./crypto/EGM.md) - Quantum-safe public-key encryption.
- dsync: [dsync/EGM.md](./dsync/EGM.md) - Coordination between processes through Redis: locks, rate limits, idempotency, circuit breaker, kill switch, cache, channel and singleflight.
- http: [http/EGM.md](./http/EGM.md) - `net/http` building blocks: authentication, middleware, requests, responses, caching, health checks and server lifecycle.
- media: [media/EGM.md](./media/EGM.md) - Loads, identifies, validates and converts images, audio, documents and text.
- metrics: [metrics/EGM.md](./metrics/EGM.md) - Prometheus and expvar metrics, and a request tracker in Redis.
- security: [security/EGM.md](./security/EGM.md) - Passkeys, passwords, authenticator app codes, and tokens.
- sync: [sync/EGM.md](./sync/EGM.md) - Concurrency and resilience within one process: retry, throttle, rate limit, circuit breaker, pipelines and more.
- telemetry: [telemetry/EGM.md](./telemetry/EGM.md) - Sends events to slog, OpenTelemetry and Prometheus, and adds tracing to HTTP and databases.
- text: [text/EGM.md](./text/EGM.md) - Document formats: MHTML web archives.
- types: [types/EGM.md](./types/EGM.md) - Small packages for values, collections, validation and text.

`sync` and `dsync` have packages with the same names (`cache`, `circuitbreaker`, `lock`, `ratelimit`). In `sync` the state belongs to one process; in `dsync` it can be shared through Redis.

## Global Invariants
- Modules depend on released versions of each other. There is no `go.work` and no `replace` directive, so a local change does not reach another module until it is tagged and the version is raised. [dsync/singleflight/go.mod:github.com/alextanhongpin/core/dsync/lock]
- Applications own the Redis client: `dsync` never closes it. [dsync/idempotent/idempotent.go:NewWithRedis]
- `dsync/ratelimit` and `dsync/circuitbreaker` keep their logic in Redis Functions. Run `Setup` at startup, and again if Redis loses its data. [dsync/ratelimit/code.go:Setup] [dsync/circuitbreaker/code.go:Setup]

## Global Side Effects
- `dsync` and `metrics.Tracker` write to the Redis that the application passes in. [metrics/tracker.go:Tracker]
- `telemetry.NewTracer` replaces the tracer provider of the whole process and sends spans over the network. [telemetry/tracer.go:NewTracer]
- `http/server` listens for process signals, and `ListenAndServeForever` can start and stop processes. [http/server/server.go:Config.WaitGroup] [http/server/forever.go:Config.ListenAndServeForever]

## System Verification
- There is no command for the whole repository. Run `go test ./...` in the directory of the module you changed (the nearest one with a `go.mod`).
- `dsync` tests start Redis in a container, so they need Docker. `metrics` skips its Redis tests when it has neither Docker nor `REDIS_ADDR`.
