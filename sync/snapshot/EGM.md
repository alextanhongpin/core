# snapshot

## Overview
Counts changes and fires a policy when both its change count and its elapsed time are reached, for example to decide when to save state. It does not save anything itself.

For installation and examples, see the [README](./README.md).

## Interface
- `Snapshot` / `New(cfg)` / `MustNew(cfg)`: also return a stop function; `MustNew` panics on invalid configuration. [snapshot.go:Snapshot] [snapshot.go:New] [snapshot.go:MustNew]
- `Inc()` and `Add(n)`: record changes. [snapshot.go:Snapshot.Inc] [snapshot.go:Snapshot.Add]
- `Chan`, `Subscribe` and `Go`: receive the `Policy` that fired; promoted from the embedded `*broadcast.Broadcast[Policy]`. [snapshot.go:Snapshot]
- `Policy` and `DefaultPolicies()`. [snapshot.go:Policy] [snapshot.go:DefaultPolicies]
- `Config`, `DefaultConfig`, `WithDefaults`, `Validate`: buffer size and policies. [snapshot.go:Config] [snapshot.go:DefaultConfig] [snapshot.go:Config.WithDefaults] [snapshot.go:Config.Validate]
- Builds on: [broadcast](../broadcast/EGM.md). [go.mod:github.com/alextanhongpin/core/sync/broadcast]

## Invariants
- Do not call the promoted `Send`; it would send a false notification. [snapshot.go:Snapshot]
- Policies are checked in order of `After`. When one fires, the count and the elapsed time start again. [snapshot.go:New] [snapshot.go:Snapshot.loop]
- A nil `Policies` selects the defaults, but an empty slice is an error. [snapshot.go:Config.WithDefaults] [snapshot.go:Config.Validate]
- `Add` ignores `n <= 0`, and the count stops at the largest int. [snapshot.go:Snapshot.Add] [snapshot.go:Snapshot.loop]
- Slow subscribers can block the loop, and then `Add` too. [snapshot.go:Snapshot.loop] [snapshot.go:Snapshot.Add]
- Changes that have not fired a policy are lost on stop. [snapshot.go:Snapshot.loop]

## Side Effects
- `New` starts a counting goroutine and a broadcast dispatcher. [snapshot.go:New]
- Runs a ticker if any policy has a nonzero `After`. [snapshot.go:Snapshot.loop] [snapshot.go:minInterval]
- Stop interrupts pending notifications and waits for the goroutines. [snapshot.go:New]

## Verification
- Run from this directory: `go test ./...`
