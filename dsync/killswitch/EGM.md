# killswitch

## Overview
Turns features and routes off on all replicas without a deploy. Switches are fields of one Redis hash. Each process polls the hash, and requests only read memory.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `Config`, `New`, `MustNew`: hash key, refresh interval, timeout, `Retry-After` and error callback; the zero value works. [killswitch.go:Config] [killswitch.go:New] [killswitch.go:MustNew]
- `Switches.Load`, `Switches.Run`: refresh once, or keep refreshing until the context ends. [killswitch.go:Switches.Load] [killswitch.go:Switches.Run]
- `Switches.TurnOff`, `Switches.TurnOn`: change a switch for all processes. [killswitch.go:Switches.TurnOff] [killswitch.go:Switches.TurnOn]
- `Switches.IsOff`, `Switches.Check`, `Switches.All`: read from memory. [killswitch.go:Switches.IsOff] [killswitch.go:Switches.Check] [killswitch.go:Switches.All]
- `Switches.Middleware`: answer 503 with `Retry-After` while a switch is off. [http.go:Switches.Middleware]
- Errors: `ErrOff`, `ErrEmptyName`. [killswitch.go:ErrOff] [killswitch.go:ErrEmptyName]

## Invariants
- A field that is present means off; its value is the reason. An unknown name is on. [killswitch.go:Switches.IsOff] [killswitch.go:Switches.TurnOff]
- When a refresh fails, the last known state stays. Nothing is off before the first successful load. [killswitch.go:Switches.Load] [killswitch.go:New]
- The stored map is never changed in place, only replaced. [killswitch.go:Switches]
- Each Redis call and its memory update run under one semaphore, so an old refresh cannot undo a newer change. [killswitch.go:Switches.exclusive]
- The operator's reason is never sent to clients or put in `Check` errors. [http.go:Switches.Middleware] [killswitch.go:Switches.Check]
- Other processes see a change at their next refresh (default every 5s, up to 20% sooner). [killswitch.go:Config] [killswitch.go:Switches.Run]
- `Middleware` panics on an empty name. [http.go:Switches.Middleware]

## Side Effects
- Reads (`HGETALL`) and changes (`HSET`, `HDEL`) one Redis hash, by default `killswitch`. [killswitch.go:Switches.Load] [killswitch.go:Switches.TurnOff] [killswitch.go:Switches.TurnOn]
- `Run` blocks; the caller starts it in a goroutine. `New` starts nothing and contacts nothing. [killswitch.go:Switches.Run] [killswitch.go:New]
- Failed refreshes in `Run` go to `OnError`, or to `slog` by default. [killswitch.go:Config.withDefaults]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
