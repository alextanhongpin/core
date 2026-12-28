# singleflight

## Overview
Removes duplicate work across processes. `Group.Do` runs one callback per key while the others wait. `Cache.LoadOrStore` builds a read-through JSON cache on it. Leases come from [lock](../lock/EGM.md), at the version pinned in `go.mod`, so changes in `../lock` apply here only after that version is raised.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `Config`, `New`, `MustNew`: lease TTL, wait limit and poll interval for a `Group`. [group.go:Config] [group.go:New] [group.go:MustNew]
- `Group.Do`: run the callback or wait for the caller that is running it. [group.go:Group.Do]
- `CacheConfig`, `NewCache[T]`, `MustNewCache[T]`: a read-through cache. [cache.go:CacheConfig] [cache.go:NewCache] [cache.go:MustNewCache]
- `Cache.LoadOrStore`: return the cached value, or compute it in one caller and store it. [cache.go:Cache.LoadOrStore]
- `OK`: the message published when a lease is released. [group.go:OK]
- Errors: `ErrTimeout`, `ErrSubscriptionClosed`; `lock.ErrExpired` when the fill lease was lost before storing. [group.go:ErrTimeout] [group.go:ErrSubscriptionClosed] [cache.go:Cache.store]

## Invariants
- Callers on the same `Group` get the leader's error, unless the leader's own context ended: then they start over and one of them leads. Callers in other processes only learn that it finished, not whether it succeeded. [group.go:Group.Do] [group.go:Group.doOrWait]
- `did` is true only for the caller whose callback ran and succeeded. [group.go:Group.Do]
- Calling `Do` with the same key inside the callback deadlocks. [group.go:Group.Do]
- Pub/Sub messages are only hints; waiters check the lease key and also poll it. [group.go:Group.wait]
- A value is stored only if the caller still holds the lease; one Lua script checks and writes. [cache.go:publishCache] [cache.go:Cache.store]
- That script uses two keys, so Redis Cluster is not supported. [cache.go:publishCache]
- If the caller gives up, a running getter gets 30 more seconds, so it must not use anything that ends with the request. [fill.go:abandonedFillTimeout] [fill.go:Group.doFill]
- `LoadOrStore` returns `redis.Nil` if three leaders elsewhere finished without storing a value, if the stored value is gone before it is read back, or if the getter returns it. [cache.go:remoteFillAttempts] [cache.go:Cache.LoadOrStore]
- `ttl` 0 means no expiry; negative or below 1 ms is an error. [cache.go:Cache.LoadOrStore]

## Side Effects
- Creates, renews and deletes a lease key named `singleflight:lease:<sha256>`. [group.go:leaseKey] [group.go:Group.do]
- Publishes `OK` on the channel with the lease key's name; each remote waiter opens a subscription. [group.go:Group.unlock] [group.go:Group.wait]
- `Cache` stores JSON under the exact key given. [cache.go:Cache.store]
- Starts a renewal goroutine per leader and a fill goroutine per miss, which can outlive the call. [group.go:Group.do] [fill.go:Group.doFill]
- The Redis client is never closed; closing it early makes running fills fail. [group.go:New] [cache.go:NewCache]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
