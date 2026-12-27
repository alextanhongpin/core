# chain

## Overview
Applies a list of middleware to a handler in a predictable order.

Usage examples: [README.md](./README.md).

## Interface
- `Middleware` is `func(http.Handler) http.Handler`. [chain.go:Middleware]
- `Handler(h, mws...)`: wraps an `http.Handler`. [chain.go:Handler]
- `MiddlewareFunc` is `func(http.HandlerFunc) http.HandlerFunc`. [chain.go:MiddlewareFunc]
- `HandlerFunc(h, mws...)`: wraps an `http.HandlerFunc`. [chain.go:HandlerFunc]

## Invariants
- The first middleware listed is the outermost and runs first. [chain.go:Handler] [chain.go:HandlerFunc]
- With no middleware, the handler is returned unchanged. [chain.go:Handler] [chain.go:HandlerFunc]

## Side Effects
None

## Verification
- Run from the `http` directory: `go test ./chain`
