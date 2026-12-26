# broadcast

## Overview
One dispatcher goroutine delivers each value to every subscriber in turn. A slow subscriber slows down everyone.

For installation and examples, see the [README](./README.md).

## Interface
- `New[T]() (*Broadcast[T], func())`: starts the dispatcher and returns a stop function. [broadcast.go:New] [broadcast.go:Broadcast]
- `Send(v)`: blocks until the dispatcher accepts the value or stop begins. [broadcast.go:Broadcast.Send]
- `Chan()`: subscribes until stop. [broadcast.go:Broadcast.Chan]
- `Subscribe()`: subscribes and also returns an unsubscribe function. [broadcast.go:Broadcast.Subscribe]
- `Go(fn)`: runs `fn` for each value on one goroutine per subscription. [broadcast.go:Broadcast.Go]

## Invariants
- Create it with `New`; the zero value is not usable. [broadcast.go:Broadcast]
- An accepted `Send` is not a delivery guarantee: stop or unsubscribe can drop the value. [broadcast.go:Broadcast.Send] [broadcast.go:Broadcast.Subscribe]
- Callbacks must not call stop, `Send`, `Chan`, `Subscribe` or `Go` on the same instance, because they can deadlock. [broadcast.go:New]
- A subscriber channel is closed only while its mutex is held, so it is never closed during a send. [broadcast.go:subscriber] [broadcast.go:subscriber.close]
- Stop and unsubscribe can be called more than once and concurrently. [broadcast.go:New] [broadcast.go:Broadcast.Subscribe]
- Values are shared, not copied. [broadcast.go:Broadcast]

## Side Effects
- `New` starts the dispatcher goroutine; `Go` starts one more per call. [broadcast.go:New] [broadcast.go:Broadcast.Go]
- Stop closes all subscriber channels and waits for the dispatcher and running callbacks. [broadcast.go:New]

## Verification
- Run from this directory: `go test ./...`
