# lock

## Overview
Serializes work per key. `KeyLock` waits for the key; `TryLock` fails at once if it is held.

For installation and examples, see the [README](./README.md).

## Interface
- `KeyLock` / `New()`: the zero value is also ready to use. [lock.go:KeyLock] [lock.go:New]
- `KeyLock.Lock(key)`: waits for the key and returns a value with `Unlock()`. [lock.go:KeyLock.Lock] [lock.go:unlocker]
- `KeyLock.Has(key)` and `KeyLock.Size()`: report map entries, not held locks. [lock.go:KeyLock.Has] [lock.go:KeyLock.Size]
- `TryLock` / `NewTryLock()`: the zero value is also ready to use. [try_lock.go:TryLock] [try_lock.go:NewTryLock]
- `TryLock.TryAcquire(key)`: returns an unlock function for this acquisition only. [try_lock.go:TryLock.TryAcquire]
- `TryLock.TryLock(key)` and `TryLock.Unlock(key)`: `Unlock` releases the key whoever holds it. [try_lock.go:TryLock.TryLock] [try_lock.go:TryLock.Unlock]
- `TryLock.RunInLock(key, fn)`: runs `fn` under the lock or returns `ErrLocked`. [try_lock.go:TryLock.RunInLock] [try_lock.go:ErrLocked]
- `ErrNotFound` and `ErrExpired`: exported, but not returned by this package's code. [lock.go:ErrNotFound] [lock.go:ErrExpired]

## Invariants
- Keep the value returned by `KeyLock.Lock` until you call `Unlock`; entries are held by weak reference. [lock.go:KeyLock]
- `KeyLock.Lock` takes no context, so waiting cannot be canceled. [lock.go:KeyLock.Lock]
- Keep the padding in `entry`: without it, the allocator can keep idle entries alive and leak map slots. [lock.go:entry]
- An unlock function from `TryAcquire` never releases someone else's later lock, and can be called more than once. [try_lock.go:TryLock.TryAcquire]

## Side Effects
- `KeyLock.Lock` stores a map entry and registers a runtime cleanup that removes it after garbage collection. [lock.go:KeyLock.Lock]
- Locks exist only in process memory. [lock.go:KeyLock] [try_lock.go:TryLock]

## Verification
- Run from this directory: `go test ./...`
