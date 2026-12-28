# throttle

## Overview
Protects a resource by limiting how many calls run at once. `Throttler` queues a few extra calls; `Shedder` never queues and rejects less important calls first.

For installation and examples, see the [README](./README.md).

## Interface
- `Throttler` / `New(cfg)` / `MustNew(cfg)`: `Do(ctx, fn)` runs `fn` when a slot is free. [throttle.go:Throttler] [throttle.go:New] [throttle.go:MustNew] [throttle.go:Throttler.Do]
- `Config`, `DefaultConfig`, `WithDefaults`, `Validate`: limit, queue size and queue timeout. [throttle.go:Config] [throttle.go:DefaultConfig] [throttle.go:Config.WithDefaults] [throttle.go:Config.Validate]
- `ErrCapacityExceeded` (no room) and `ErrTimeout` (waited too long). [throttle.go:ErrCapacityExceeded] [throttle.go:ErrTimeout]
- `Shedder` / `NewShedder(cfg)` / `MustNewShedder(cfg)`: `Do(ctx, priority, fn)`. [shed.go:Shedder] [shed.go:NewShedder] [shed.go:MustNewShedder] [shed.go:Shedder.Do]
- `ShedderConfig`: a limit per priority and an `OnReject` hook. [shed.go:ShedderConfig]
- `Priority` values `Normal` (the zero value), `Critical`, `Low`; `String` gives a label. [shed.go:Priority] [shed.go:Normal] [shed.go:Critical] [shed.go:Low] [shed.go:Priority.String]
- `Func(fn, t)`: wraps a typed function. [func.go:Func]
- `HTTP(next, t)` and `ShedHTTP(next, s, classify)`: answer 503 with `Retry-After: 1` when a request is not admitted. `ShedHTTP` panics if `s` or `classify` is nil. [http.go:HTTP] [shed.go:ShedHTTP]

## Invariants
- At most `Limit` calls run and `BacklogLimit` calls wait; the rest get `ErrCapacityExceeded`. [throttle.go:New] [throttle.go:Throttler.Do]
- `BacklogTimeout` limits only the wait for a slot, not `fn`. [throttle.go:Throttler.Do]
- Slots are released when `fn` returns or panics. [throttle.go:Throttler.Do] [shed.go:Shedder.Do]
- `ShedderConfig.Limit` is required, and the limits must satisfy `LowLimit <= NormalLimit <= Limit`. Each is compared with all running calls, whatever their priority. [shed.go:ShedderConfig] [shed.go:ShedderConfig.validate]
- Unknown priorities are treated as `Low`. [shed.go:Shedder.Do]
- `classify` and `OnReject` must be safe for concurrent use. Do not base `classify` on a client header alone. [shed.go:ShedHTTP] [shed.go:ShedderConfig.OnReject]
- Leave long-lived requests and health checks out of the HTTP adapters. [http.go:HTTP]

## Side Effects
- `Do` holds an in-memory slot while `fn` runs. [throttle.go:Throttler.Do] [shed.go:Shedder.acquire]
- `OnReject` is called synchronously for each call rejected for lack of capacity. [shed.go:Shedder.Do]
- The HTTP adapters write the 503 response themselves. [http.go:HTTP]

## Verification
- Run from this directory: `go test ./...`
