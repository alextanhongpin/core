# circuitbreaker

## Overview
Stops calling a dependency after too many failures, then lets probes through to see if it has recovered. State is local to the process.

For installation and examples, see the [README](./README.md).

## Interface
- `CircuitBreaker` / `New(cfg)` / `MustNew(cfg)`: `MustNew` panics on invalid configuration. [circuitbreaker.go:CircuitBreaker] [circuitbreaker.go:New] [circuitbreaker.go:MustNew]
- `Do(fn)`: runs `fn`, or returns `ErrOpened` without running it. [circuitbreaker.go:CircuitBreaker.Do] [circuitbreaker.go:ErrOpened]
- `Status()` and `SetStatus(status)`: read or override the state. [circuitbreaker.go:CircuitBreaker.Status] [circuitbreaker.go:CircuitBreaker.SetStatus]
- `Status` values `Unknown`, `Closed`, `HalfOpen`, `Opened`, `Disabled`, `ForcedOpen`; `Int`, `String` and `ParseStatus` convert them. `ParseStatus` returns `Unknown` for other text; do not pass that to `SetStatus`, because `Do` then panics. [circuitbreaker.go:Status] [circuitbreaker.go:Unknown] [circuitbreaker.go:Closed] [circuitbreaker.go:HalfOpen] [circuitbreaker.go:Opened] [circuitbreaker.go:Disabled] [circuitbreaker.go:ForcedOpen] [circuitbreaker.go:Status.Int] [circuitbreaker.go:Status.String] [circuitbreaker.go:ParseStatus]
- `Config`, `DefaultConfig`, `WithDefaults`, `Validate`: thresholds, periods, probe limit and failure weights. [circuitbreaker.go:Config] [circuitbreaker.go:DefaultConfig] [circuitbreaker.go:Config.WithDefaults] [circuitbreaker.go:Config.Validate]
- `Ignore(err)`: marks an error as neither success nor failure. [circuitbreaker.go:Ignore]
- `Func(fn, cb)`: wraps a typed function. [func.go:Func]
- `Transporter` / `NewTransporter(rt, cb, options...)`: an `http.RoundTripper` that counts 5xx responses as failures. [transporter.go:Transporter] [transporter.go:NewTransporter] [transporter.go:Transporter.RoundTrip]
- `TransporterOption` / `WithFailedResponse()`: returns the 5xx response to the caller instead of an error. Use it under a retrying transport. [transporter.go:TransporterOption] [transporter.go:WithFailedResponse]

## Invariants
- Create it with `New` or `MustNew`; the zero value is not usable. [circuitbreaker.go:CircuitBreaker]
- While closed, failures are counted in a fixed window that starts at the first failure; successes do not reset it. [circuitbreaker.go:CircuitBreaker.inc] [circuitbreaker.go:CircuitBreaker.Do]
- Nil hooks add weight by default: a `context.DeadlineExceeded` error adds 2, and a slow failed call adds 1 to 4. Use hooks that return 0 to count every failure once. [circuitbreaker.go:DefaultConfig] [circuitbreaker.go:Config.WithDefaults]
- `SlowCallCount` adds weight only to calls that return an error; slow successes are not counted as failures. [circuitbreaker.go:CircuitBreaker.Do] [circuitbreaker.go:Config.SlowCallCount]
- Any failure while half-open opens the breaker again. [circuitbreaker.go:CircuitBreaker.halfOpen]
- A result that started in an older state does not change the current state. [circuitbreaker.go:CircuitBreaker.generation] [circuitbreaker.go:CircuitBreaker.Do]
- `HalfOpenMaxCalls` limits concurrent probes; zero means no limit. A panic in `fn` releases the probe slot. [circuitbreaker.go:Config.HalfOpenMaxCalls] [circuitbreaker.go:CircuitBreaker.Do]
- Opened becomes half-open on the next `Do` after `OpenTimeout`, not on a timer, so `Status` can still say `opened`. [circuitbreaker.go:CircuitBreaker.begin] [circuitbreaker.go:CircuitBreaker.Status]
- `Func` and `Transporter` ignore errors caused by the caller canceling, but not expired deadlines. [circuitbreaker.go:ignoreCanceled]
- `FailureCount` and `SlowCallCount` may be called concurrently. [circuitbreaker.go:CircuitBreaker]

## Side Effects
- `Do` changes the shared state under a mutex, which is not held while `fn` runs. [circuitbreaker.go:CircuitBreaker.Do]
- `RoundTrip` sends the request through the wrapped transport (`http.DefaultTransport` if nil). [transporter.go:NewTransporter] [transporter.go:Transporter.RoundTrip]
- `RoundTrip` closes the request body when the breaker is open. It drains up to 4 KiB of a discarded response and closes it. [transporter.go:Transporter.RoundTrip]

## Verification
- Run from this directory: `go test ./...`
