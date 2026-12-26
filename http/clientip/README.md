# clientip

Middleware that finds the real client IP behind your proxies and stores it in
the request context. `r.RemoteAddr` is left alone.

```go
realIP, err := clientip.New(clientip.Config{
	// Your load balancers, as narrow as possible.
	TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")},
})
if err != nil {
	log.Fatal(err)
}
http.ListenAndServe(":8080", realIP(mux))

// In a handler:
addr, ok := clientip.FromContext(r.Context())
```

`ok` is false when the peer has no IP address, for example on a unix socket.

## Which address is used

| Situation | Client IP |
|---|---|
| No `TrustedProxies`, or the peer is not one of them | The peer; the header is ignored |
| `X-Forwarded-For` from a trusted peer | The first untrusted address from the right |
| Every address is trusted | The leftmost |
| A malformed entry is reached | The last trusted address before it |
| Header missing | The peer |

Clients can send `X-Forwarded-For` themselves and proxies append to it, so the
left side can be forged. That is why it is read from the right.

## Choosing the header

Only one header is read. Set `Header` if your proxy sends a single address:

```go
clientip.Config{TrustedProxies: cloudflare, Header: "CF-Connecting-IP"}
```

The proxy must **overwrite** this header. If it passes on the client's value,
clients can choose their IP. If the header is repeated or holds a list, it is
ignored and the peer is used. The RFC 7239 `Forwarded` header is not supported.

Anyone who can connect from a trusted address can also choose their IP. Do not
trust a range that clients share, and do not let clients bypass the proxy.

## Rate limiting

One IPv6 client usually owns a whole /64, so a limit per address is easy to
bypass. `RateLimitKey` returns the address for IPv4 and the /64 prefix for
IPv6. With [`dsync/ratelimit`](../../dsync/ratelimit/), placed after this
middleware:

```go
KeyFunc: func(r *http.Request) (string, error) {
	addr, ok := clientip.FromContext(r.Context())
	if !ok {
		return "", errors.New("no client IP")
	}
	return "rl:ip:" + clientip.RateLimitKey(addr), nil
},
```
