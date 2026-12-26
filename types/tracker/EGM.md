# tracker

## Overview
Logs the steps, result and duration of one operation with `log/slog`.

See the [README](./README.md) for examples.

## Interface
- `New(ctx, attrs...)` uses the default logger; `NewWithLogger(ctx, logger, attrs...)` takes one. [tracker.go:New] [tracker.go:NewWithLogger]
- `Tracker.Debug`, `Tracker.Info`, `Tracker.Warn` and `Tracker.Log` record steps. [tracker.go:Tracker] [tracker.go:Tracker.Debug] [tracker.go:Tracker.Info] [tracker.go:Tracker.Warn] [tracker.go:Tracker.Log]
- `Tracker.Done` logs success with the duration. [tracker.go:Tracker.Done]
- `Tracker.Error` and `Tracker.Errorf` log a failure and return the error. [tracker.go:Tracker.Error] [tracker.go:Tracker.Errorf]
- `Tracker.SetAttrs` adds attributes to later records. [tracker.go:Tracker.SetAttrs]
- `NewNoop()` returns a `Noop` with the same methods and no output. [noop.go:NewNoop] [noop.go:Noop]

## Invariants
- `Done` logs at most once, and not at all after `Error` or `Errorf`, so `defer t.Done(...)` is safe. [tracker.go:Tracker.Done] [tracker.go:Tracker.Error]
- `Error(nil)` logs nothing and returns nil. [tracker.go:Tracker.Error]
- `SetAttrs` must not run at the same time as other methods; logging methods are safe for concurrent use. [tracker.go:Tracker.SetAttrs] [tracker.go:Tracker]
- Source locations depend on fixed call-stack depths, so wrapping a method reports the wrapper's line; use `Log` with a larger depth. [tracker.go:callerPC] [tracker.go:Tracker.Log]
- `Tracker` and `Noop` must keep the same method set. [tracker.go:tracker]

## Side Effects
- Writes records to the given `slog` handler and ignores handler errors. [tracker.go:Tracker.logCtx]
- The timer starts when the tracker is created. [tracker.go:NewWithLogger]

## Verification
- Run from the `types` directory: `go test ./tracker`
