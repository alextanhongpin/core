# lock

## Overview
Runs a callback while holding a Redis lease on a key, so that normally one process works on that key. A lease is not a fencing token: after a long pause or a Redis failover, two holders can overlap. [singleflight](../singleflight/EGM.md) uses this package for its leases.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `Config`, `DefaultConfig`, `New`, `MustNew`: lease TTL, renewal ratio and retry policy. [lock.go:Config] [lock.go:DefaultConfig] [lock.go:New] [lock.go:MustNew]
- `Locker.Do`: acquire, run the callback, renew and release. [lock.go:Locker.Do]
- `Backend`, `Client`, `NewClient`: the token-checked lease contract and its Redis implementation. [client.go:Backend] [client.go:Client] [client.go:NewClient]
- `Retry`, `DefaultRetry`, `NoRetry`: wait for a busy key, or fail at once. [lock.go:Retry] [lock.go:DefaultRetry] [lock.go:NoRetry]
- `Func`, `Doer`: wrap a function so that every call holds a lease. [func.go:Func] [func.go:Doer]
- Errors: `ErrLocked` (held by another), `ErrExpired` (lease lost), `ErrLockTimeout` (ran past the TTL without renewal). [lock.go:ErrLocked] [lock.go:ErrExpired] [lock.go:ErrLockTimeout]

## Invariants
- Renewal and release act only if the key still holds the caller's token. [client.go:Client.Extend] [client.go:Client.Unlock]
- Locking again with the same token succeeds and resets the TTL, so a resent command is safe. [client.go:Client.Lock]
- `Config{}` has renewal off. Use `DefaultConfig` for a 30s lease with renewal. [lock.go:Config.WithDefaults] [lock.go:DefaultConfig]
- Expiry is counted from before the Redis call, so the local view never outlives the key. [lock.go:Locker.Do]
- `Do` waits for the callback to return, so the callback must stop when its context is canceled. [lock.go:Locker.Do]
- Calling `Do` with the same key inside the callback deadlocks (with `NoRetry` it returns `ErrLocked`). [lock.go:Locker.Do]
- Callers in one process queue per key before asking Redis; only the context limits that wait. With `NoRetry` they do not queue: `Do` returns `ErrLocked` at once. [lock.go:NoRetry] [lock.go:Locker] [lock.go:Locker.Do]
- Redis 8.4+ is required (`SET IFDEQ`, `DELEX`). [client.go:Client]

## Side Effects
- Writes, renews and deletes one Redis string per held key, under the exact key given. [client.go:Client.Lock] [client.go:Client.Extend] [client.go:Client.Unlock]
- Runs a renewal goroutine while the callback runs. [lock.go:Locker.Do]
- Release uses a detached 5-second context, and also runs after an acquisition whose outcome is unknown. [lock.go:Locker.Do]
- The Redis client is never closed. [client.go:NewClient]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
