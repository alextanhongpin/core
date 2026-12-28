# goroutine

## Overview
Manages the lifetime of background work: starting new work cancels the previous one, and stop waits for all of it.

For installation and examples, see the [README](./README.md).

## Interface
- `Goroutine` / `New()`: the zero value is also ready to use. [goroutine.go:Goroutine] [goroutine.go:New]
- `Start(ctx, fn)`: cancels the previous function and starts `fn`. [goroutine.go:Goroutine.Start]
- `Stop()`: cancels the current function and waits for every started one. [goroutine.go:Goroutine.Stop]

## Invariants
- `Start` does not wait for the previous function, so two can overlap. [goroutine.go:Goroutine]
- Functions must return when their context is canceled, or `Stop` blocks forever. [goroutine.go:Goroutine.Stop]
- Functions must never call `Stop` on the same instance, because `Stop` waits for them. They must not call `Start` while `Stop` is waiting, because `Stop` holds the mutex. [goroutine.go:Goroutine.Stop]

## Side Effects
- Each `Start` creates one goroutine and one child context. [goroutine.go:Goroutine.start]

## Verification
- Run from this directory: `go test ./...`
