# middleware

Request logging, panic recovery, CORS and security headers middleware. Each
is a `func(http.Handler) http.Handler`, so they compose with
[`chain`](../chain/).

```go
logger := slog.Default()

h := chain.Handler(mux,
	middleware.Logger(logger), // outside Recovery, so that panics are logged as 500
	middleware.Recovery(logger),
	middleware.CORS(middleware.CORSConfig{
		AllowedOrigins:   []string{"https://app.example.com"},
		AllowCredentials: true,
	}),
)
```

- **`Logger`** logs method, path, remote address, user agent, status, bytes
  written and duration after each request.
- **`Recovery`** logs a panic and replies 500. If the handler already wrote
  the response, the status cannot change. `http.ErrAbortHandler` is
  re-panicked so `net/http` aborts the connection.
- **`CORS`** only adds headers for allowed `Origin`s. Listed origins are
  echoed back with `Vary: Origin` (and credentials, if enabled); `"*"` is
  answered with `Access-Control-Allow-Origin: *` and never with credentials.
  Only real preflights (`OPTIONS` with `Origin` and
  `Access-Control-Request-Method`) are answered with 204; other requests,
  including plain `OPTIONS`, reach the handler.

## Security headers

```go
secure, err := middleware.NewSecurityHeaders(middleware.SecurityHeadersConfig{
	FrameOptions:          "DENY",
	ContentSecurityPolicy: "default-src 'self'",
})
```

Put it first in the chain, so that errors from other middleware carry the
headers too.

| Header | Default | Turn off |
|---|---|---|
| `Strict-Transport-Security` | `max-age=15552000` (180 days) | `HSTSMaxAge: -1` |
| `X-Content-Type-Options` | `nosniff` | `DisableNosniff: true` |
| `X-Frame-Options` | `SAMEORIGIN` | `FrameOptions: middleware.HeaderOff` |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | `ReferrerPolicy: middleware.HeaderOff` |
| `Content-Security-Policy` | not sent | |
| `Permissions-Policy` | not sent | |

- Browsers remember HSTS for the whole max-age, even after you turn it off.
  Start with a short `HSTSMaxAge` if you are not sure that HTTPS will stay.
- `HSTSIncludeSubdomains` makes HTTP-only subdomains unreachable, and
  `HSTSPreload` takes months to undo. Both are off by default.
- A handler can replace a header with `w.Header().Set` or remove it with `Del`.
  `httputil.ReverseProxy` adds the backend's headers instead of replacing, so
  remove duplicates in its `ModifyResponse`.

## See also

For the client IP behind proxies, see [`clientip`](../clientip/). For rate
limiting and concurrency limits, see the table in the [module README](../).
