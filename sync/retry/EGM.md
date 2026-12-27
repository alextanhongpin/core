# retry

## Overview
Repeats failed calls one after another. A shared budget stops retries when most calls fail, so retries do not add to an overload.

For installation and examples, see the [README](./README.md).

## Interface
- `Retry` / `New(cfg)`: `Do(ctx, fn)` runs `fn` at most `MaxRetries + 1` times. [retry.go:Retry] [retry.go:New] [retry.go:Retry.Do]
- `Runner` interface and `Func(fn, runner)`, which wraps a typed function. [retry.go:Runner] [retry.go:Func]
- `Config`, `DefaultConfig`, `WithDefaults`, `Validate`: retries, backoff, error policy and budget. [config.go:Config] [config.go:DefaultConfig] [config.go:Config.WithDefaults] [config.go:Config.Validate]
- Error policies `DefaultRetryable` and `NonRetryableErrors(targets...)`. [config.go:DefaultRetryable] [config.go:NonRetryableErrors]
- Errors `ErrLimitExceeded`, `ErrThrottled`, `ErrCanceled`. [retry.go:ErrLimitExceeded] [retry.go:ErrThrottled] [retry.go:ErrCanceled]
- Budget: `Limiter` interface, `Throttler` / `NewThrottler(cfg)`, and `NoopThrottler` / `NewNoopThrottler()` to turn it off. Both have `Allow` and `Success`. [throttle.go:Limiter] [throttle.go:Throttler] [throttle.go:NewThrottler] [throttle.go:Throttler.Allow] [throttle.go:Throttler.Success] [throttle.go:NoopThrottler] [throttle.go:NewNoopThrottler] [throttle.go:NoopThrottler.Allow] [throttle.go:NoopThrottler.Success]
- `ThrottlerConfig`, `DefaultThrottlerConfig`, `WithDefaults`, `Validate`: budget size and refill per success. [throttle.go:ThrottlerConfig] [throttle.go:DefaultThrottlerConfig] [throttle.go:ThrottlerConfig.WithDefaults] [throttle.go:ThrottlerConfig.Validate]
- `RoundTripper` / `NewRoundTripper(transport, runner, options...)`: an `http.RoundTripper` that retries. [round_tripper.go:RoundTripper] [round_tripper.go:NewRoundTripper] [round_tripper.go:RoundTripper.RoundTrip]
- `RoundTripperOption`: `WithStatusCodeHandler`, `WithRetryableRequest`, `WithRetryAfter`. `DefaultStatusCodeHandler` retries 408, 425, 500, 502, 503 and 504, but not 429. [round_tripper.go:RoundTripperOption] [round_tripper.go:WithStatusCodeHandler] [round_tripper.go:WithRetryableRequest] [round_tripper.go:WithRetryAfter] [round_tripper.go:DefaultStatusCodeHandler]
- Deprecated aliases of the backoff package: `Backoff`, `ConstantBackoff`, `LinearBackoff`, `ExponentialBackoff` and their constructors. [backoff.go:Backoff] [backoff.go:ConstantBackoff] [backoff.go:LinearBackoff] [backoff.go:ExponentialBackoff] [backoff.go:NewConstantBackoff] [backoff.go:NewLinearBackoff] [backoff.go:NewExponentialBackoff]
- Builds on: [backoff](../backoff/EGM.md). [go.mod:github.com/alextanhongpin/core/sync/backoff]

## Invariants
- Create `Retry` with `New`; the zero value is not usable. `Config{}` makes one call and no retries. [retry.go:Retry] [retry.go:New]
- The first call is always allowed; only retries use the budget. Retries stop once half of it is used, and only successes refill it, not time. [retry.go:Retry.Do] [throttle.go:Throttler.Allow] [throttle.go:Throttler.Success]
- `DefaultRetryable` does not retry deadline errors. `NonRetryableErrors` does, unless you list `context.DeadlineExceeded`. `context.Canceled` is never retried. [config.go:DefaultRetryable] [config.go:NonRetryableErrors] [retry.go:Retry.Do]
- Only GET, HEAD, OPTIONS, TRACE, PUT and DELETE are retried by default, and only if the body can be sent again (`GetBody`). [round_tripper.go:defaultRetryableRequest] [round_tripper.go:RoundTripper.RoundTrip]
- When status retries run out, the caller gets the last response with a nil error and must close its body. [round_tripper.go:RoundTripper.RoundTrip]
- A custom `Runner` must call back synchronously, one call at a time. [retry.go:Runner]
- `Func` callers must clean up resources returned by every attempt, including failed ones. [retry.go:Func]

## Side Effects
- `Do` waits between attempts; canceling the context ends the wait. [retry.go:Retry.Do]
- `Do` updates the budget, which is shared by everything that uses the same `Limiter`. [retry.go:Retry.Do] [throttle.go:Throttler]
- `RoundTrip` sends requests through the wrapped transport (`http.DefaultTransport` if nil). It drains up to 4 KiB of a discarded response and closes it. [round_tripper.go:NewRoundTripper] [round_tripper.go:discard]
- `WithRetryAfter` adds a wait, up to its maximum, when the server asks for one. [round_tripper.go:WithRetryAfter]

## Verification
- Run from this directory: `go test ./...`
