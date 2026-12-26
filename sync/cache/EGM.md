# cache

## Overview
Lets callers share an instance per key without keeping it alive. Once nobody holds a value, the garbage collector may remove it.

For installation and examples, see the [README](./README.md).

## Interface
- `Cache[K, V]` / `New(create)`: `create` builds a `*V` on a miss. [cache.go:Cache] [cache.go:New]
- `LoadOrCreate(key) (*V, bool, error)`: the bool is true if the value already existed. [cache.go:Cache.LoadOrCreate]

## Invariants
- Keep a strong reference for as long as you need the value; the cache does not keep it alive. [cache.go:Cache]
- Concurrent misses can each call `create`, but only one result is stored and all callers get it. `create` must be safe to run more than once per key. [cache.go:Cache.LoadOrCreate]
- Nothing is stored if `create` returns an error or a nil value; a nil value is reported as an error. [cache.go:Cache.LoadOrCreate]
- Cleanup removes an entry only if it still holds the same weak pointer, so a newer value is not deleted. [cache.go:Cache.LoadOrCreate]

## Side Effects
- Registers a runtime cleanup per stored value, which later deletes the map entry. [cache.go:Cache.LoadOrCreate]

## Verification
- Run from this directory: `go test ./...`
