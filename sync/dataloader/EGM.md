# dataloader

## Overview
Collects keys for a short time, loads them with one batch call, and gives callers of the same key the same result.

For installation and examples, see the [README](./README.md).

## Interface
- `DataLoader[K, V]` / `New(ctx, fn, cfg)` / `MustNew(ctx, fn, cfg)`: also return a stop function; `MustNew` panics on invalid configuration. [dataloader.go:DataLoader] [dataloader.go:New] [dataloader.go:MustNew]
- `Load(key)`: waits for the result. [dataloader.go:DataLoader.Load]
- `LoadContext(ctx, key)`: the same, but `ctx` can end this caller's wait. [dataloader.go:DataLoader.LoadContext]
- `LoadMany(keys...)`: returns one `Result` per key, in order, each with its own error. [dataloader.go:DataLoader.LoadMany] [dataloader.go:Result]
- `Config`, `DefaultConfig`, `WithDefaults`, `Validate`: batch interval, batch size and buffer size. [dataloader.go:Config] [dataloader.go:DefaultConfig] [dataloader.go:Config.WithDefaults] [dataloader.go:Config.Validate]
- `ErrNotFound` (key missing from the batch result) and `ErrCanceled` (loader stopped). [dataloader.go:ErrNotFound] [dataloader.go:ErrCanceled]
- `Func(fn, dl)`: turns a function that takes a loaded value into one that takes its key. [func.go:Func]
- Builds on: [cache](../cache/EGM.md), [pipeline](../pipeline/EGM.md). [go.mod:github.com/alextanhongpin/core/sync/cache] [go.mod:github.com/alextanhongpin/core/sync/pipeline]

## Invariants
- Batches run one at a time, so a slow batch delays all queued keys. [dataloader.go:DataLoader] [dataloader.go:DataLoader.background]
- The batch function must honor cancellation and must not call stop. [dataloader.go:New]
- Canceling `LoadContext` affects only that caller, not the batch or other waiters. [dataloader.go:DataLoader.LoadContext]
- Results, including errors, are held by weak reference: a later load can reuse them or fetch again after garbage collection. There is no method to remove a key. [dataloader.go:DataLoader.cache] [dataloader.go:DataLoader.load]
- A batch error is given to every key in that batch. [dataloader.go:DataLoader.background]

## Side Effects
- `New` starts a background worker; `LoadContext` starts a goroutine to queue each new key. [dataloader.go:New] [dataloader.go:DataLoader.load]
- Calls the supplied batch function, which does any I/O. [dataloader.go:DataLoader.background]
- Stop cancels pending loads with `ErrCanceled` and waits for the worker and queueing goroutines. [dataloader.go:New]

## Verification
- Run from this directory: `go test ./...`
