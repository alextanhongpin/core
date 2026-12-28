# server

`net/http` servers with timeouts and graceful shutdown.

```go
// One server; blocks until SIGINT/SIGTERM or a listen error.
if err := server.ListenAndServe(":8080", mux); err != nil {
	log.Fatal(err)
}

// Several servers sharing one lifecycle.
err := server.WaitGroup(
	server.New(":8080", api),
	server.New(":9090", metrics),
)
```

- `New(addr, h)` returns an `*http.Server` with 5 s read, read-header and
  write timeouts. The write timeout cuts off long-lived responses (SSE,
  large downloads); see [Timeouts](#timeouts).
- `WaitGroup(servers...)` starts every server and returns when a signal
  arrives (nil) or any server fails to listen (the joined errors). Either
  way it shuts all servers down, giving in-flight requests 5 s. Request
  contexts stay valid during that grace period and are canceled afterwards
  (unless the server sets its own `BaseContext`).
- `ListenAndServeForever(addr, h)` (Unix only) supports binary upgrades:
  `SIGUSR2` starts a new copy of the executable that binds the same port
  with `SO_REUSEPORT` and sends `SIGQUIT` to the old process (found via the
  `APP_PPID` environment variable), which then drains and exits. `SIGTERM`,
  `SIGQUIT` and `SIGINT` shut down gracefully. Errors are fatal (it calls
  `log.Fatal`), except that a failed upgrade is only logged and the old process
  keeps serving. Prefer your orchestrator's rolling restarts when available.

## Timeouts

Every function above is also a method on `Config`:

```go
cfg := server.Config{
	WriteTimeout:    30 * time.Second,
	ShutdownTimeout: 20 * time.Second,
}
if err := cfg.ListenAndServe(":8080", mux); err != nil {
	log.Fatal(err)
}
```

| Field | Default | Limits |
| --- | --- | --- |
| `ReadHeaderTimeout` | 5 s | Reading the request headers |
| `ReadTimeout` | 5 s | Reading the whole request, including the body |
| `WriteTimeout` | 5 s | From the end of the request headers to the end of the response |
| `IdleTimeout` | `ReadTimeout` | Waiting for the next request on a keep-alive connection |
| `ShutdownTimeout` | 5 s | Finishing in-flight requests after a shutdown signal |

Zero means the default; a negative value disables the timeout.

- `WriteTimeout` does not cancel `r.Context()`. To stop slow handlers, wrap
  routes in `http.TimeoutHandler` with a shorter time than `WriteTimeout`.
- To stream from one route only, keep `WriteTimeout` and clear it in that
  handler: `http.NewResponseController(w).SetWriteDeadline(time.Time{})`.
- `ShutdownTimeout` belongs to `cfg.WaitGroup`, not to the `*http.Server`
  from `cfg.New`. Keep it below your orchestrator's grace period (30 s by
  default in Kubernetes).
- Behind a load balancer, set `IdleTimeout` above the load balancer's idle
  timeout, or it may reuse a connection that the server is closing.
