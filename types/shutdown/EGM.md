# shutdown

## Overview
Collects cleanup callbacks, runs them concurrently at shutdown and joins their errors.

See the [README](./README.md) for examples.

## Interface
- `Shutdown` is a slice of `func(context.Context) error`; the zero value is ready to use. [shutdown.go:Shutdown]
- `Shutdown.Append(fn)` registers a callback. [shutdown.go:Shutdown.Append]
- `Shutdown.Wait(ctx) error` runs all callbacks and waits for them. [shutdown.go:Shutdown.Wait]

## Invariants
- `Wait` returns only when every callback returns, even after `ctx` is done, so callbacks must respect the context. [shutdown.go:Shutdown.Wait]
- Callbacks run at the same time, so they must not depend on each other's order. [shutdown.go:Shutdown.Wait]
- Errors are joined in registration order; errors matching a done context's error are dropped. [shutdown.go:Shutdown.Wait]
- A nil callback passed to `Append` is ignored. [shutdown.go:Shutdown.Append]
- `Append` has no lock; register callbacks from one goroutine before calling `Wait`. [shutdown.go:Shutdown.Append]

## Side Effects
- `Wait` starts one goroutine per callback, and runs all callbacks again if called twice. [shutdown.go:Shutdown.Wait]
- The package does not listen for OS signals; the caller decides when to call `Wait`. [shutdown.go:Shutdown.Wait]

## Verification
- Run from the `types` directory: `go test ./shutdown`
