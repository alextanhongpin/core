# health

## Overview
Reports whether the process is alive and whether its dependencies are ready, for load balancers and orchestrators.

Usage examples: [README.md](./README.md).

## Interface
- `New(version) *Handler`. [health.go:New] [health.go:Handler]
- `Handler.AddCheck(name, Checker)`: adds or replaces a check. [health.go:Handler.AddCheck] [health.go:Checker]
- `Handler.Live`: always replies 200. [health.go:Handler.Live]
- `Handler.Ready`, and `Handler.Health` which is the same: run all checks. [health.go:Handler.Ready] [health.go:Handler.Health]
- `DatabaseCheck(ping)` and `HTTPCheck(url, timeout)`: ready-made checkers. [health.go:DatabaseCheck] [health.go:HTTPCheck]
- Response types `Response`, `Check` and `Status` (`healthy`, `degraded`, `unhealthy`). [health.go:Response] [health.go:Check] [health.go:Status]

## Invariants
- `Ready` replies 503 if any check is unhealthy or has an unknown status. Degraded checks still give 200. [health.go:Handler.Ready]
- `Ready` waits for every check, and checks get no context, so each checker must limit its own time. [health.go:Handler.Ready] [health.go:Checker]
- Checkers run concurrently on every call, so they must be safe for concurrent use and must not panic. [health.go:Handler.Ready]
- Checks may be added while requests are served. [health.go:Handler.AddCheck]

## Side Effects
- Runs each checker in its own goroutine. [health.go:Handler.Ready]
- `HTTPCheck` sends a GET request to the given URL. [health.go:HTTPCheck]
- `DatabaseCheck` and `HTTPCheck` log dependency errors to `slog.Default`; the response has only a generic message. [health.go:DatabaseCheck] [health.go:HTTPCheck]

## Verification
- Run from the `http` directory: `go test ./health`
