# server

## Overview
Creates and runs `net/http` servers with safe timeouts and a clean shutdown. See the [reliability guide](../RELIABILITY.md) for how to choose the values.

Usage examples: [README.md](./README.md).

## Interface
- `New(addr, h)`, `ListenAndServe(addr, h)` and `WaitGroup(servers...)`: use the default timeouts. [server.go:New] [server.go:ListenAndServe] [server.go:WaitGroup]
- `Config` has the same functions as methods, with your timeouts. [config.go:Config] [config.go:Config.New] [config.go:Config.ListenAndServe] [server.go:Config.WaitGroup]
- `DefaultConfig()` and `Config.WithDefaults()`. [config.go:DefaultConfig] [config.go:Config.WithDefaults]
- `ListenAndServeForever(addr, h)`, also on `Config`: supports binary upgrades, on Unix only. [forever.go:ListenAndServeForever] [forever.go:Config.ListenAndServeForever]
- `MB`: one megabyte in bytes. [server.go:MB]

## Invariants
- A zero timeout means the default (5 seconds; `IdleTimeout` follows `ReadTimeout`), and a negative one disables it. [config.go:Config] [config.go:DefaultConfig]
- `WriteTimeout` does not cancel the request context, so keep handler deadlines below it. [config.go:Config.WriteTimeout]
- `ShutdownTimeout` applies only when the server runs through a `Config` method, not to the `*http.Server` itself. [config.go:Config.New]
- If one server fails to listen, all of them are shut down and the errors are returned together. [server.go:Config.WaitGroup]
- Request contexts stay valid during the shutdown grace period and are canceled after it, unless a server sets its own `BaseContext`. [server.go:Config.WaitGroup]

## Side Effects
- Opens listeners and blocks until SIGINT, SIGTERM or a listen failure. [server.go:Config.WaitGroup]
- Sets `BaseContext` on the given servers if it is nil. [server.go:Config.WaitGroup]
- Logs start, stop and errors to `slog.Default()`. [server.go:Config.WaitGroup]
- On SIGUSR2, `ListenAndServeForever` sets `APP_PPID` and starts a new copy of the program. [forever.go:Config.upgradeLoop] [forever.go:spawnChild]
- The new process binds the same port with `SO_REUSEPORT` and sends SIGQUIT to the process in `APP_PPID`. [forever.go:control] [forever.go:killParent]
- `ListenAndServeForever` ends the process itself, with `os.Exit` or `log.Fatal`, so deferred calls in `main` do not run. [forever.go:Config.upgradeLoop] [forever.go:Config.ListenAndServeForever]

## Verification
- Run from the `http` directory: `go test ./server`
