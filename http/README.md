# HTTP utilities

Small, independent packages for `net/http` services, in one Go module:

```sh
go get github.com/alextanhongpin/core/http
```

| Package | Purpose |
| --- | --- |
| [auth](./auth/) | Basic auth and JWT bearer middleware; JWT signing and verification. |
| [chain](./chain/) | Compose middleware, first listed outermost. |
| [clientip](./clientip/) | Client IP behind trusted proxies. |
| [contextkey](./contextkey/) | Typed, collision-free context keys. |
| [handler](./handler/) | `BaseHandler` for controllers: decode, respond, log errors. |
| [health](./health/) | Liveness and readiness handlers with dependency checks. |
| [httpcache](./httpcache/) | ETags with 304 responses, and a cache for public GETs. |
| [middleware](./middleware/) | Request logging, panic recovery, CORS, security headers. |
| [pagination](./pagination/) | Cursor (keyset) and offset pagination helpers. |
| [request](./request/) | Bounded JSON/form decoding and typed parameter values. |
| [requestid](./requestid/) | Assign and propagate a validated request ID. |
| [response](./response/) | JSON envelopes and error-to-status mapping. |
| [server](./server/) | Servers with timeouts, graceful shutdown, Unix binary upgrades. |
| [templ](./templ/) | `html/template` layouts with optional hot reload. |
| [webhook](./webhook/) | HMAC-SHA256 webhook signing and verification. |

Use the standard library where it already covers a need: Go 1.22+
`http.ServeMux` patterns (`"POST /users/{id}"`, `r.PathValue`) for routing,
`http.MaxBytesHandler` for body limits, and `http.TimeoutHandler` for handler
deadlines.

Traffic control lives next to the primitives it uses:

| Need | Use |
| --- | --- |
| Rate limit shared by all replicas (Redis) | [`dsync/ratelimit`](../dsync/ratelimit/) `NewMiddleware` |
| Rate limit per process | [`sync/ratelimit`](../sync/ratelimit/) `HTTP` |
| Limit concurrent requests | [`sync/throttle`](../sync/throttle/) `HTTP` |
| Same, rejecting less important requests first | [`sync/throttle`](../sync/throttle/) `ShedHTTP` |
| Run a retried POST once (`Idempotency-Key`, Redis) | [`dsync/idempotent`](../dsync/idempotent/) `NewMiddleware` |
| Turn a route off on all replicas (Redis) | [`dsync/killswitch`](../dsync/killswitch/) `Middleware` |
| Circuit breaker for outgoing calls | [`sync/circuitbreaker`](../sync/circuitbreaker/) `NewTransporter` |

See [Building reliable HTTP servers](./RELIABILITY.md) for how to choose, order
and configure them.

## Example

```go
type UserController struct{ handler.BaseHandler }

func (c *UserController) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateUserRequest // implements Validate() error
	if err := c.ReadJSON(r, &req); err != nil {
		c.Next(w, r, err) // 400 or 413 for a bad body, 400 for validation errors, mapped status for cause errors
		return
	}
	c.Body(w, User{Name: req.Name}, http.StatusCreated)
}

func main() {
	logger := slog.Default()
	users := &UserController{BaseHandler: handler.BaseHandler{}.WithLogger(logger)}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /users", users.Create)

	h := chain.Handler(mux,
		func(next http.Handler) http.Handler {
			return requestid.Handler(next, "X-Request-Id", uuid.NewString)
		},
		middleware.Logger(logger),
		middleware.Recovery(logger),
		func(next http.Handler) http.Handler {
			// Rejects requests without a token. BearerHandler lets them through.
			return auth.BearerHandlerWithConfig(next, auth.BearerAuthConfig{
				Secret: []byte(os.Getenv("JWT_SECRET")),
			})
		},
	)

	if err := server.ListenAndServe(":8080", h); err != nil {
		log.Fatal(err)
	}
}
```

## Verification

```sh
cd http
go vet ./...
go test -race ./...
```
