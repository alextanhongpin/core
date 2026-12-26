# backoff

## Overview
Calculates how long to wait before an attempt. It never sleeps: the caller owns waiting and cancellation.

For installation and examples, see the [README](./README.md).

## Interface
- `Backoff` interface: `At(attempts int) time.Duration`. [backoff.go:Backoff]
- `Constant` / `NewConstant(period)`: the same delay every time. [backoff.go:Constant] [backoff.go:NewConstant] [backoff.go:Constant.At]
- `Linear` / `NewLinear(period)`: `Period * attempts`. [backoff.go:Linear] [backoff.go:NewLinear] [backoff.go:Linear.At]
- `Exponential` / `NewExponential(base, cap)`: a random delay in `[0, min(Base * 2^attempts, Cap))`. [backoff.go:Exponential] [backoff.go:NewExponential] [backoff.go:Exponential.At]

## Invariants
- Delays are never negative; a nonpositive period, base or cap gives zero. [backoff.go:Constant.At] [backoff.go:Linear.At] [backoff.go:Exponential.At]
- Large attempt numbers do not overflow: `Linear` stops at the largest duration, `Exponential` limits the exponent to 62 and the delay to `Cap`. [backoff.go:Linear.At] [backoff.go:Exponential.At]
- Do not change the exported fields while other goroutines call `At`. [backoff.go:Constant] [backoff.go:Linear] [backoff.go:Exponential]

## Side Effects
- `Exponential.At` reads the global `math/rand/v2` source. There is no other state or I/O. [backoff.go:Exponential.At]

## Verification
- Run from this directory: `go test ./...`
