# promise

## Overview
Represents a result that arrives later. A promise is settled once and can be awaited many times.

For installation and examples, see the [README](./README.md).

## Interface
- `Promise[T]` / `New(ctx, fn)`: runs `fn` in a goroutine and settles with its result. [promise.go:Promise] [promise.go:New]
- `Deferred(ctx)`, `WithResolvers(ctx)`, `Resolve(ctx, v)`, `Reject(ctx, err)`: create promises that are settled by hand or already settled. [promise.go:Deferred] [promise.go:WithResolvers] [promise.go:Resolve] [promise.go:Reject]
- Methods `Await`, `Status`, `Resolve`, `Reject`, `Abort`. [promise.go:Promise.Await] [promise.go:Promise.Status] [promise.go:Promise.Resolve] [promise.go:Promise.Reject] [promise.go:Promise.Abort]
- `Status` values `StatusPending`, `StatusFulfilled`, `StatusRejected`. [promise.go:Status] [promise.go:StatusPending] [promise.go:StatusFulfilled] [promise.go:StatusRejected]
- Combinators `All`, `AllSettled` (returns `Result` values), `Any`, `Race`. [promise.go:All] [promise.go:AllSettled] [promise.go:Result] [promise.go:Any] [promise.go:Race]
- `Map[K, V]` / `NewMap(ctx)`: weakly held promises by key. [promise.go:Map] [promise.go:NewMap]
- `Channel[T]` / `NewChannel(ctx)`: a single-value channel with `Send`, `Recv`, `Close`, `Done`. [channel.go:Channel] [channel.go:NewChannel] [channel.go:Channel.Send] [channel.go:Channel.Recv] [channel.go:Channel.Close] [channel.go:Channel.Done]
- Builds on: [cache](../cache/EGM.md). [go.mod:github.com/alextanhongpin/core/sync/cache]

## Invariants
- Only the first settlement counts; later ones do nothing. [channel.go:Channel.Send] [promise.go:Promise]
- Settle or abort every `Deferred` promise. Otherwise its context stays registered with the parent and leaks. [promise.go:Promise] [promise.go:Deferred]
- With `Map`, the caller that gets `loaded == false` must settle or abort the promise. When callers race to create a key, the losing promises are dropped unsettled and stay registered with the context given to `NewMap` until it ends. [promise.go:NewMap] [promise.go:Map]
- `Abort` does not wait for the function given to `New`, which must honor cancellation itself. [promise.go:Promise.Abort] [promise.go:New]
- Combinators do not abort the other promises. They panic when called without any. [promise.go:Race] [promise.go:Any] [promise.go:All] [promise.go:AllSettled]
- `All` and `AllSettled` keep the input order. [promise.go:All] [promise.go:AllSettled]

## Side Effects
- `New` starts a goroutine. [promise.go:New]
- `Race`, `Any` and `All` start one waiter per promise and wait for those waiters before returning. [promise.go:observe]
- Each promise registers a child context with its parent. [channel.go:NewChannel]

## Verification
- Run from this directory: `go test ./...`
