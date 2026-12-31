# cache

## Overview
Typed key/value storage over raw-byte backends. `Storage` is the common contract, `Redis` and `FS` implement it for bytes, and `Cache[T]` adds encoding on top. Fills are coalesced inside one process only; use [singleflight](../singleflight/EGM.md) to fill once across processes.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `Storage[T]`: the contract of every backend: load, store, compare-and-swap, TTL and delete. [storage.go:Storage]
- `Config{Storage, Codec}`, `New[T]`, `MustNew[T]`: build a typed cache; `Storage` is required, `Codec` defaults to JSON. [cache.go:Config] [cache.go:New] [cache.go:Config.WithDefaults]
- `Cache[T]`: `Storage` for typed values. [cache.go:Cache]
- `NewRedis`, `MustNewRedis`: byte storage on a caller-owned `*redis.Client`. [redis.go:NewRedis] [redis.go:MustNewRedis]
- `NewFS`: byte storage with one file per key in a directory; `FS.Size` counts value files. [fs.go:NewFS] [fs.go:FS.Size]
- `GoFunc`: memoizes a function in any byte storage, with no expiry. [func.go:GoFunc]
- `Codec`, `JSONCodec`, `GobCodec`: value encoding. [codec.go:Codec] [codec.go:JSONCodec] [codec.go:GobCodec]
- Errors: `ErrNotExist`, `ErrExists`, `ErrClosed` (`FS` only). [errors.go:ErrNotExist] [errors.go:ErrExists] [errors.go:ErrClosed]

## Invariants
- When storing, `ttl > 0` expires the key and `ttl <= 0` keeps it forever; in `Expire`, `ttl <= 0` deletes the key. [storage.go:Storage] [redis.go:noExpiry] [fs.go:FS.Expire]
- `CompareAndSwap` and `CompareAndDelete` return `ErrNotExist` for both a missing key and a different value. [redis.go:Redis.CompareAndSwap] [fs.go:FS.CompareAndDelete]
- `Cache` compares encoded bytes, so the codec must encode equal values identically. [cache.go:Cache.CompareAndSwap]
- `LoadOrCreate` runs one `create` per key per process. Other processes may run it at the same time; the first write wins. [storage.go:loadOrCreate] [redis.go:Redis.LoadOrCreate]
- If the caller that started a fill gives up, `create` gets 30 more seconds, so it must not use anything that ends with the request. [storage.go:abandonedFillTimeout] [storage.go:detach]
- A panic in `create` is raised again in the callers still waiting. [storage.go:fillPanic] [storage.go:loadOrCreate]
- Only one `FS` may use a directory at a time: its lock is a mutex inside the process. [fs.go:FS]
- `FS` files start with an 8-byte big-endian expiry in Unix nanoseconds (0 means none) and are named by the SHA-256 of the key. Changing either orphans stored data. [fs.go:expirySize] [fs.go:fileName]
- `GoFunc` names must be unique per function in a storage, because the key is the name plus a hash of the argument. [func.go:GoFunc]
- `Redis` compare operations need Redis 8.4+ (`SET IFDEQ`, `DELEX`), `LoadOrStore` and `LoadOrCreate` need 7.0+ (`SET NX GET`), and `LoadAndDelete` needs 6.2+ (`GETDEL`). [redis.go:Redis.CompareAndSwap] [redis.go:Redis.CompareAndDelete] [redis.go:Redis.LoadOrStore] [redis.go:Redis.LoadAndDelete]

## Side Effects
- `Redis` reads and writes string keys under the exact key given; it adds no prefix. [redis.go:Redis]
- `Redis.Close` does nothing. `Cache.Close` closes its storage. [redis.go:Redis.Close] [cache.go:Cache.Close]
- `NewFS` creates the directory with mode 0700 and files with mode 0600; an existing directory keeps its mode. Writes go to a temp file, then fsync and rename. [fs.go:NewFS] [fs.go:FS.writeFile]
- `FS` deletes an expired file when it is next read; nothing sweeps in the background. [fs.go:FS.load]
- `LoadOrCreate` starts a goroutine that can outlive the call. [storage.go:detach]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
