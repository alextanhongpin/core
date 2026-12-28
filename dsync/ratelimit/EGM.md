# ratelimit

## Overview
Rate limiters that share one quota per key across replicas. Each decision is one atomic Lua function in `code.lua`, using the Redis clock. `FixedWindow` is simple but allows bursts at window edges; `GCRA` spreads requests evenly.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `Setup`: install the Lua library in Redis. Run it at every startup, before using a limiter. [code.go:Setup]
- `RateLimiter`: `Allow`, `AllowN`, `Limit`, `LimitN`. [interfaces.go:RateLimiter]
- `NewFixedWindow`, `NewGCRA` and their `Must` variants. [fixed_window.go:NewFixedWindow] [fixed_window.go:MustNewFixedWindow] [gcra.go:NewGCRA] [gcra.go:MustNewGCRA]
- `Config{Limit, Period, Burst}`: default 100 per minute; only `GCRA` uses `Burst`. [config.go:Config] [config.go:DefaultConfig]
- `Result`: verdict, remaining quota, reset and retry times. [interfaces.go:Result]
- `NewMiddleware`, `MustNewMiddleware`, `MiddlewareConfig`: HTTP middleware; `Limiter`, `KeyFunc` and `OnFailure` are required. [http.go:NewMiddleware] [http.go:MustNewMiddleware] [http.go:MiddlewareConfig]
- `FailurePolicy`: `FailOpen`, `FailClosed`, `FailLocal`. [http.go:FailurePolicy]
- `Decision`: what `Observe` receives for each request, except when the client is gone before the limiter answers. [http.go:Decision]
- Redis functions `rl_fixed_window` and `rl_gcra` in the library `ratelimit`. [code.lua:rl_fixed_window] [code.lua:rl_gcra] [code.go:LibraryName]
- Errors: `ErrNotSetup`, `ErrEmptyKey`, `ErrNegative`, `ErrCoolingDown`. [errors.go:ErrNotSetup] [errors.go:ErrEmptyKey] [errors.go:ErrNegative] [http.go:ErrCoolingDown]

## Invariants
- Function names, argument order and the four return values are shared with deployed versions: change them only by adding functions. [code.lua:register_function] [interfaces.go:parseResult]
- An error is not a denial; callers must decide what to do when Redis fails. [fixed_window.go:FixedWindow.LimitN] [gcra.go:GCRA.LimitN]
- Batches are all or nothing, and a denied batch uses no quota. `n == 0` only looks. [code.lua:fixed_window] [code.lua:gcra]
- `GCRA` never allows a batch above `Burst+1`, and needs `Period/Limit` of at least 1 ms. [code.lua:gcra] [config.go:Config.validateGCRA]
- Inputs stay below 2^53 so that Lua arithmetic is exact. [config.go:maxSafeInt] [config.go:validateRequest]
- A window starts at the first admitted request of a key, not at a clock boundary. [code.lua:fixed_window]
- `OnFailure` has no default. `Fallback` is required with `FailLocal` and forbidden otherwise. [http.go:MiddlewareConfig.validate]
- A `KeyFunc` error or empty key is a 500, so a missing key does not bypass the limit (except with `DryRun`). [http.go:middleware.serve] [http.go:middleware.reject]
- After 5 failures in a row the middleware skips Redis for `Cooldown`, then lets one request try. [http.go:cooldownAfter] [http.go:cooldown.ready]

## Side Effects
- `Setup` runs `FUNCTION LOAD REPLACE` on the server, on every master of a cluster or every shard of a ring. [code.go:Setup]
- Each decision is one `FCALL` that may update one expiring string key. [fixed_window.go:FixedWindow.LimitN] [gcra.go:GCRA.LimitN]
- The middleware sets `X-RateLimit-Remaining`, and `Retry-After` on 429. [http.go:middleware.serve] [http.go:middleware.reject]
- `DryRun` never rejects a request, but still uses quota. [http.go:MiddlewareConfig] [http.go:middleware.reject]
- `Observe` runs inside the request. [http.go:middleware.observe]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
