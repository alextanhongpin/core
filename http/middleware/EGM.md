# middleware

## Overview
General-purpose middleware. Each is a `func(http.Handler) http.Handler`, so it can be composed with [chain](../chain/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `Logger(*slog.Logger)`: logs each finished request. [middleware.go:Logger]
- `Recovery(*slog.Logger)`: turns a panic into a logged 500. [middleware.go:Recovery]
- `CORS(CORSConfig)` and `DefaultCORSConfig()`. [middleware.go:CORS] [middleware.go:CORSConfig] [middleware.go:DefaultCORSConfig]
- `NewSecurityHeaders(SecurityHeadersConfig)` and `MustNewSecurityHeaders`. [security_headers.go:NewSecurityHeaders] [security_headers.go:MustNewSecurityHeaders] [security_headers.go:SecurityHeadersConfig]
- `HeaderOff`: turns off a header that is sent by default. [security_headers.go:HeaderOff]

## Invariants
- `Logger` does not log a request whose handler panics through it, so put it outside `Recovery`. [middleware.go:Logger] [middleware.go:Recovery]
- `Recovery` panics again on `http.ErrAbortHandler`, and cannot change the status once the response has started. [middleware.go:Recovery]
- An empty `AllowedOrigins` allows every origin. With `*`, credentials headers are never sent. [middleware.go:CORS]
- Only real preflights (`OPTIONS` with an allowed `Origin` and `Access-Control-Request-Method`) are answered directly; all other requests reach the handler. [middleware.go:CORS]
- CORS defaults: methods GET, POST, PUT, PATCH, DELETE, HEAD and OPTIONS; headers `Accept`, `Content-Type`, `Content-Length` and `Authorization`; `MaxAge` 86400 seconds. A negative `MaxAge` leaves the header out. [middleware.go:CORS]
- `NewSecurityHeaders` rejects an `HSTSMaxAge` between 0 and 1 second, HSTS options while HSTS is off, a `FrameOptions` other than `DENY`, `SAMEORIGIN` or `HeaderOff`, and control characters in a value. [security_headers.go:SecurityHeadersConfig.validate]
- `HSTSPreload` needs `HSTSIncludeSubdomains` and a max age of at least 365 days. [security_headers.go:SecurityHeadersConfig.validate]
- Security headers are set before the handler runs, so the handler can replace or remove them. [security_headers.go:NewSecurityHeaders]

## Side Effects
- Writes request and panic records to the given logger. [middleware.go:Logger] [middleware.go:Recovery]
- Sets CORS headers, and adds `Vary: Origin` unless `*` is allowed. [middleware.go:CORS]
- Sends HSTS for 180 days by default. Browsers remember it even after it is turned off. [security_headers.go:SecurityHeadersConfig.withDefaults] [security_headers.go:SecurityHeadersConfig.HSTSMaxAge]

## Verification
- Run from the `http` directory: `go test ./middleware`
