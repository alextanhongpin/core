# mock

## Overview
A small base for hand-written test doubles: canned string options per method, plus recording of call arguments. Uses [structs](../structs/EGM.md) to list method names.

See the [README](./README.md) for examples.

## Interface
- `New(v, options) *Mock` creates a mock for the exported methods of `v`. [mock.go:New] [mock.go:Mock]
- `Mock.Call(args...) string` records the arguments and returns the method's next option. [mock.go:Mock.Call]
- `Mock.Calls()` returns a copy of the recorded arguments by method. [mock.go:Mock.Calls]
- `Options` and `Calls` are forms of `Map[T]`, which has `Values`, `With` and `Del`. [options.go:Options] [options.go:Calls] [options.go:Map] [options.go:Map.Values] [options.go:Map.With] [options.go:Map.Del]

## Invariants
- `New` panics when `v` is nil or an option names a method that `v` lacks. [mock.go:New]
- `Call` finds the method name from the call stack, so call it directly from the exported method, not from a helper or closure. [mock.go:Mock.Call] [mock.go:callerMethodName]
- Options repeat in a cycle; a method without options gets an empty string. [mock.go:Mock.Call]
- `Map.With` returns a copy, while `Map.Del` changes the map in place. [options.go:Map.With] [options.go:Map.Del]
- A `Mock` is safe for concurrent use. [mock.go:Mock]

## Side Effects
- `Call` stores every argument list in memory for the life of the mock. [mock.go:Mock.Call]

## Verification
- Run from the `types` directory: `go test ./mock`
