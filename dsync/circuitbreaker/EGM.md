# circuitbreaker

## Overview
A circuit breaker shared through Redis, so all replicas stop calling a failing dependency together. State changes happen in the Lua functions in `code.lua`; Go admits calls, weighs failures and reports results.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `Setup`: install the Lua library in Redis. Run it at every startup, before `Do` or `SetStatus`. [code.go:Setup]
- `Config`, `DefaultConfig`, `New`, `MustNew`: thresholds, windows, open timeout and failure weights; zero fields get defaults. [circuitbreaker.go:Config] [circuitbreaker.go:DefaultConfig] [circuitbreaker.go:New] [circuitbreaker.go:MustNew]
- `CircuitBreaker.Do`: run a function through the breaker for a key. [circuitbreaker.go:CircuitBreaker.Do]
- `CircuitBreaker.SetStatus`, `CircuitBreaker.Status`: set or read the state by hand. [circuitbreaker.go:CircuitBreaker.SetStatus] [circuitbreaker.go:CircuitBreaker.Status]
- `Func`: wrap a function so that every call goes through a breaker. [func.go:Func]
- `Status`: `Unknown`, `Closed`, `HalfOpen`, `Opened`, `Disabled`, `ForcedOpen`. [circuitbreaker.go:Status]
- Redis functions `cb_begin`, `cb_commit`, `cb_set_status` in the library `circuitbreaker`. [code.lua:cb_begin] [code.lua:cb_commit] [code.lua:cb_set_status] [code.go:LibraryName]
- Errors: `ErrOpened` (the function was not called), `ErrNotSetup`. [circuitbreaker.go:ErrOpened] [code.go:ErrNotSetup]
- `Options`: a deprecated alias of `Config`. [circuitbreaker.go:Options]

## Invariants
- Function names, argument order, return values and hash fields are shared with deployed versions: only add to them. [code.lua:register_function]
- Status numbers are stored in Redis and must match in Go and Lua. [circuitbreaker.go:Status] [code.lua:FORCED_OPEN]
- Every transition raises the generation; results from calls admitted in another generation are ignored. [code.lua:transition] [code.lua:commit]
- The failure window starts at the first failure and later failures do not extend it. Each half-open success does extend its period. [code.lua:commit]
- One failure in `HalfOpen` reopens the breaker. Probes are not limited to one at a time. [code.lua:commit] [circuitbreaker.go:CircuitBreaker.Do]
- A missing key means `Closed`. [code.lua:begin] [circuitbreaker.go:CircuitBreaker.Status]
- `context.Canceled` is not counted when the caller's own context was canceled; an expired deadline is. [circuitbreaker.go:CircuitBreaker.Do]
- If Redis fails before the call, `Do` returns that error without running the function (fails closed). [circuitbreaker.go:CircuitBreaker.Do]
- Redis 7.4+ is required for `HPEXPIRE`; `Setup` checks for it. [code.go:install]

## Side Effects
- `Setup` runs `FUNCTION LOAD REPLACE` on the server, on every master of a cluster or every shard of a ring. [code.go:Setup]
- `Do` makes one Redis call, and a second after a counted failure or a half-open probe. [circuitbreaker.go:CircuitBreaker.Do]
- The second call is detached from the caller's context and limited to 5 seconds. [circuitbreaker.go:commitTimeout]
- State is one hash per key, with fields that expire once the breaker is healthy. [code.lua:transition]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
