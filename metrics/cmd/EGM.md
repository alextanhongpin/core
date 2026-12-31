# metrics/cmd

## Overview

A runnable example of the [metrics](../EGM.md) `Tracker`. It serves a hello page, records each request in Redis, and publishes the day's statistics at `/debug/vars`.

## Interface

- `main` is the server entry point; it takes no flags. [main.go:main]
- Routes: `GET /` (tracked hello page) and `GET /debug/vars` (expvar output). [main.go:main] [main.go:hello]

## Invariants

- The Redis address (`localhost:6379`) and listen address (`localhost:8080`) are fixed in code. [main.go:client] [main.go:main]
- Users are identified by `RemoteAddr`, which includes the port, so unique counts are only illustrative. [main.go:main]

## Side Effects

- Listens on port 8080 of localhost only and reads and writes Redis. [main.go:main] [main.go:client]
- Publishes the expvar variable `stats`, which queries Redis each time it is read. [main.go:main]
- Writes JSON logs to standard output and exits with status 1 if the server stops. [main.go:main]

## Verification

- Run: `go test ./...` from `metrics/` (the module root)
