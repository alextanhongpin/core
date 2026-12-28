# httpcache

Two middlewares that save work on repeated reads:

| | `NewETag` | `NewCache` |
|---|---|---|
| Saves | Bandwidth: answers `304 Not Modified` when the client already has the response | Work: the handler does not run on a hit |
| Handler runs | Always | Only on a miss |
| Use it for | Any GET, including per-user ones | Expensive GETs whose response is **the same for every user** |

## Quick start

```go
h := chain.Handler(products,
	middleware.Recovery(logger),
	httpcache.MustNewETag(httpcache.ETagConfig{}),
	httpcache.MustNewCache(httpcache.CacheConfig{
		Store: httpcache.NewMemoryStore(16 << 20), // At most about 16 MiB.
		TTL:   time.Minute,
	}),
)
```

A runnable version is in [example_test.go](example_test.go): `go test -run Example -v ./httpcache`.

**Order matters:**

- Recovery goes outside the cache, so that a panic is never mistaken for a complete response.
- ETag goes outside the cache, so that hits can become a 304 too.
- Compression goes outside both, so that one cached copy serves every encoding.
- Request ID, rate limiting and anything else per request go outside the cache. Headers they set before calling the cache are not stored. Headers set *inside* it are replayed to everyone.
- The cache goes outside `http.StripPrefix`. Otherwise, `/a/x` and `/b/x` have the same key.

## ETag

- Applies to 200 responses to GET and HEAD. An ETag set by the handler is kept.
- Generated ETags are weak (`W/"..."`), because an outer middleware may still compress the body.
- `If-None-Match` supports lists, `*` and weak comparison. A 304 has no body, `Content-Type`, `Content-Length` or `Content-Encoding`, and no `Last-Modified` if there is an ETag. Other headers stay.
- The response is buffered up to `MaxBytes` (default 1 MiB). Larger responses, those the handler flushes, and those that announce a `Trailer`, are streamed without a generated ETag or a 304.
- A HEAD handler that writes no body gets no generated ETag, as it would differ from the one for GET.

## Response cache

`X-Cache` tells what happened: `HIT`, `MISS` or `BYPASS`. Hits also have an `Age` header.

**Bypassed**, neither read nor stored:

- methods other than GET and HEAD
- requests with `Authorization`, `Cookie` or `Range`, or with a body
- requests for which `KeyFunc` returns `""`

**Never stored:**

- anything but a 200 (HEAD is served from a cached GET, but not stored)
- `Set-Cookie`, `Vary: *`, trailers, or `Cache-Control` with `private`, `no-store` or `no-cache`
- bodies over `MaxBytes` (default 1 MiB) or shorter than their `Content-Length`
- responses whose handler panicked, whose request was cancelled, or that could not be written in full
- responses where the handler replaced or removed a header set by an outer middleware; adding values is fine

**Lifetime** is `TTL`, or less if the response has a shorter `s-maxage`, `max-age` or `Expires`. A client's own `Cache-Control` is ignored, so that clients cannot force the handler to run.

### What you must check

The cache cannot see what your handler depends on. The default key is host, path and query. If the response depends on anything else, either list that request header in `Vary`, which makes its values part of the key, or cover it in `KeyFunc`. Common traps:

- **Other credentials**, such as `X-Api-Key`, client certificates or the client's IP address: do not cache, or return `""` from `KeyFunc`.
- **`X-Forwarded-Host` and similar**: if they end up in the body, an attacker can plant a response for everyone.

```go
KeyFunc: func(r *http.Request) string {
	if r.Header.Get("X-Api-Key") != "" {
		return "" // Bypass.
	}
	return httpcache.DefaultKey(r)
},
```

### Stores

`MemoryStore` is bounded and evicts the least recently used items. Each process has its own.

To share responses between replicas, implement `Store`. An adapter for [`dsync/cache`](../../dsync/cache):

```go
type redisStore struct{ *cache.Redis }

func (s redisStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	value, err := s.Load(ctx, key)
	if errors.Is(err, cache.ErrNotExist) {
		return nil, false, nil
	}
	return value, err == nil, err
}

func (s redisStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return s.Store(ctx, key, value, ttl)
}
```

Keys start with `httpcache:`. Set a memory limit and an eviction policy in Redis, because clients choose the query string and so the number of keys.

A store that fails or exceeds `Timeout` (default 100ms, once for reading and once for writing) counts as a miss. Set `OnError` to learn about it. go-redis only honors `Timeout` while waiting for a reply if `redis.Options.ContextTimeoutEnabled` is set.

### Not included

- **Collapsing concurrent misses.** When a popular entry expires, every request that arrives before it is stored again runs the handler. Collapsing needs rules for a leader that is cancelled, panics, streams or turns out not to be cacheable. If this matters, collapse the expensive call itself, for example with `LoadOrCreate` in `dsync/cache`.
- **Purging.** Entries only go away by TTL or eviction, so pick a TTL you can live with.
