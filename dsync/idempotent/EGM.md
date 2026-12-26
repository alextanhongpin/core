# idempotent

## Overview
Makes work safe to retry: for each key it runs a function once, stores the request and response as JSON in Redis, and replays the response to repeats. `NewMiddleware` does this for HTTP with the `Idempotency-Key` header. It does not give exactly-once execution.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `NewWithRedis`, `New`, `MustNewWithRedis`, `MustNew`: build an `Idempotent` on a Redis client or a custom `Store`. [idempotent.go:NewWithRedis] [idempotent.go:New] [idempotent.go:MustNewWithRedis] [idempotent.go:MustNew]
- `Idempotent.Handler`, `Idempotent.HandlerFunc` and their `Must` variants: wrap a `Task` or a function. [idempotent.go:Idempotent.Handler] [idempotent.go:Idempotent.HandlerFunc] [idempotent.go:Idempotent.MustHandler] [idempotent.go:Idempotent.MustHandlerFunc]
- `Handler.Do`: returns the response and whether it was replayed. [idempotent.go:Handler]
- `HandlerConfig{LockTTL, KeepTTL}`: defaults 10s and 24h. [idempotent.go:HandlerConfig] [idempotent.go:DefaultConfig]
- `Store`, `Client`, `NewClient`: the atomic storage contract and its Redis implementation. [idempotent.go:Store] [client.go:Client] [client.go:NewClient]
- `NewMiddleware`, `MustNewMiddleware`, `MiddlewareConfig`: HTTP middleware; `Idempotent` and `Scope` are required. [http.go:NewMiddleware] [http.go:MustNewMiddleware] [http.go:MiddlewareConfig]
- Errors from `Do`: `ErrRequestInFlight`, `ErrRequestMismatch`, `ErrLockConflict`, `ErrEmptyKey`. [idempotent.go:ErrRequestInFlight] [idempotent.go:ErrRequestMismatch] [idempotent.go:ErrLockConflict] [idempotent.go:ErrEmptyKey]
- Errors reported to `OnError`: `ErrResponseNotStored`, `ErrResponseTooLarge`. [http.go:ErrResponseNotStored] [http.go:ErrResponseTooLarge]

## Invariants
- A failed function stores nothing, so a retry runs it again. [idempotent.go:Idempotent.runInLock]
- Callers of a `Handler` in one process wait for each other; other processes get `ErrRequestInFlight`. The middleware never waits. [idempotent.go:Idempotent.do] [http.go:middleware.serve]
- Requests are the same only if their JSON bytes match the stored ones. [idempotent.go:parse]
- The entry is renewed every 70% of `LockTTL`; if the lease is lost, the task's context is canceled with `ErrLockConflict`. [idempotent.go:lockRefreshRatio] [idempotent.go:Idempotent.renew]
- After success the result is stored even if the caller has gone. If storing cannot be confirmed, the key is left to expire, not deleted. [idempotent.go:Idempotent.runInLock] [idempotent.go:Idempotent.commit]
- The JSON entry (`done`, `token`, `request`, `response`) stays in Redis for `KeepTTL`, so new versions must read old entries. [idempotent.go:data]
- `Scope` must return the authenticated user or tenant; an error or empty scope is a 500, so one user never gets another's response. [http.go:MiddlewareConfig] [http.go:middleware.serve]
- HTTP keys are separated by scope, method and path; query and body must also match. [http.go:middleware.serve] [http.go:digest]
- 5xx, 401, 403, 408, 409, 423, 425 and 429 responses are not stored. [http.go:storable]
- Only allowlisted headers are replayed, never `Set-Cookie`. [http.go:replayHeaders]
- Handlers under the middleware cannot stream, because the response is buffered. [http.go:recorder]
- The handler keeps running when the client disconnects, but its deadline still applies. [http.go:middleware.serve]
- Redis 8.4+ is required. [client.go:Client]

## Side Effects
- Writes one Redis string per key: first an in-flight entry, then the result for `KeepTTL`. [client.go:Client.LoadOrStore] [client.go:Client.CompareAndSwap]
- Deletes the in-flight entry after a failure or panic, with a 5-second detached context. [idempotent.go:cleanupTimeout] [idempotent.go:Idempotent.runInLock]
- Runs a renewal goroutine while the task runs. [idempotent.go:Idempotent.renew]
- The middleware reads the whole request body into memory (default limit 1 MiB). [http.go:middleware.serve] [http.go:defaultMaxBodyBytes]
- Middleware keys start with `idempotent:http:`; replays carry `Idempotent-Replayed: true`. [http.go:middleware.serve] [http.go:replayedHeader]
- The Redis client is never closed. [idempotent.go:NewWithRedis]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
