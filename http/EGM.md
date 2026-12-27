# http

## Overview
A single Go module of small `net/http` packages for authentication, middleware, request and response handling, caching, health checks and server lifecycle. This directory has no Go code of its own.

Most packages are independent. The imports between them are:

- `auth`, `clientip` and `requestid` use `contextkey`.
- `handler` uses `request`, `requestid` and `response`.
- `response` and `webhook` use `request`.

For usage examples, see [README.md](./README.md). For middleware order, timeouts and shutdown, see [RELIABILITY.md](./RELIABILITY.md).

## Subdirectories & Boundaries
- auth: [EGM.md](./auth/EGM.md) - HTTP Basic and JWT bearer authentication middleware, plus JWT signing and verification.
- chain: [EGM.md](./chain/EGM.md) - Composes middleware around a handler, first listed outermost.
- clientip: [EGM.md](./clientip/EGM.md) - Middleware that finds the client IP behind trusted proxies and stores it in the request context.
- contextkey: [EGM.md](./contextkey/EGM.md) - Typed context keys that never collide.
- handler: [EGM.md](./handler/EGM.md) - Embeddable BaseHandler that ties together request decoding, response writing and error logging.
- health: [EGM.md](./health/EGM.md) - Liveness and readiness HTTP handlers with named dependency checks.
- httpcache: [EGM.md](./httpcache/EGM.md) - ETag/304 middleware and a response cache for public GET requests, with an in-memory LRU store.
- middleware: [EGM.md](./middleware/EGM.md) - Request logging, panic recovery, CORS and security headers middleware.
- pagination: [EGM.md](./pagination/EGM.md) - Cursor (keyset) and offset pagination helpers.
- request: [EGM.md](./request/EGM.md) - Size-limited JSON and form decoding, and typed access to request values.
- requestid: [EGM.md](./requestid/EGM.md) - Middleware that gives every request a validated ID.
- response: [EGM.md](./response/EGM.md) - JSON response envelopes, error-to-status mapping, and a recording ResponseWriter.
- server: [EGM.md](./server/EGM.md) - HTTP servers with timeouts, graceful shutdown and Unix binary upgrades.
- templ: [EGM.md](./templ/EGM.md) - Loads and renders html/template files with layouts and optional hot reload.
- webhook: [EGM.md](./webhook/EGM.md) - Signs and verifies webhook requests with HMAC-SHA256.

## Verification
- Run from this directory: `go test ./...`
