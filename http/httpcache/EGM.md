# httpcache

## Overview
Saves work on repeated reads. `NewETag` saves bandwidth, but the handler still runs; `NewCache` skips the handler on a hit.

Usage examples: [README.md](./README.md).

## Interface
- `NewETag(ETagConfig)` and `MustNewETag`: add ETags and answer 304. [etag.go:NewETag] [etag.go:MustNewETag] [etag.go:ETagConfig]
- `NewCache(CacheConfig)` and `MustNewCache`: cache responses; `Store` and `TTL` are required. [cache.go:NewCache] [cache.go:MustNewCache] [cache.go:CacheConfig]
- `DefaultKey(r)`: a key from host, path and raw query. [cache.go:DefaultKey]
- `Store`: the storage interface, with `Get` and `Set`. [store.go:Store]
- `NewMemoryStore(maxBytes) *MemoryStore`: a size-limited LRU store; the default is 64 MiB. [store.go:NewMemoryStore] [store.go:MemoryStore]

## Invariants
- Use the cache only for responses that are the same for every user. The key must cover everything the response depends on, except headers listed in `Vary`. [cache.go:NewCache] [cache.go:CacheConfig.KeyFunc]
- Requests that are not GET or HEAD, that have a body, or that carry `Authorization`, `Cookie` or `Range` bypass the cache. [cache.go:cacheable]
- Only complete 200 responses to GET within `MaxBytes` are stored. `Set-Cookie`, `Vary: *`, trailers, and `Cache-Control` `private`, `no-store` or `no-cache` prevent it. [cache.go:cacheWriter.Write] [cache.go:cacheWriter.capture] [cache.go:cacheWriter.finish] [cache.go:lifetime]
- The stored lifetime is never longer than `TTL`; shorter response headers win. [cache.go:lifetime]
- A response is not stored if the handler panics, the request is canceled, or the handler replaces or removes a header set by outer middleware. [cache.go:cache.serve] [cache.go:cacheWriter.capture]
- A `Store` must be safe for concurrent use, must not modify values, and must honor its context for `Timeout` to work. [store.go:Store] [cache.go:CacheConfig.Timeout]
- Generated ETags are weak, and an ETag set by the handler is kept. [etag.go:etagWriter.finish]

## Side Effects
- Reads from and writes to the configured `Store`. [cache.go:cache.load] [cache.go:cache.save]
- Store failures count as a miss and are reported to `OnError`, synchronously. [cache.go:cache.report]
- Sets `X-Cache` (`HIT`, `MISS` or `BYPASS`) on every response, and `Age` on hits. [cache.go:cache.serve] [cache.go:entry.replay]
- Holds response bodies in memory, up to `MaxBytes` for each request. [etag.go:etagWriter.Write] [cache.go:cacheWriter.Write]
- `MemoryStore` evicts the least recently used items when it is full. [store.go:MemoryStore.Set]

## Verification
- Run from the `http` directory: `go test ./httpcache`
