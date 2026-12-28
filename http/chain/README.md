# chain

Compose middleware so the first one listed is the outermost.

```go
h := chain.Handler(mux,
	middleware.Logger(logger),   // runs first, so that panics are logged as 500
	middleware.Recovery(logger),
	authMiddleware,              // runs last, right before mux
)
// same as: Logger(Recovery(authMiddleware(mux)))
```

- `Handler(h, mws...)` takes `func(http.Handler) http.Handler` middleware.
- `HandlerFunc(h, mws...)` does the same for
  `func(http.HandlerFunc) http.HandlerFunc`.

With no middleware the handler is returned unchanged.
