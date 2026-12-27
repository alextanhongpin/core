# must

## Overview
Turns an error into a panic, for tests, examples and program startup.

See the [README](./README.md) for examples.

## Interface
- `Value(v, err)` returns `v`, or panics when `err` is not nil. [must.go:Value]
- `NoError(err)` panics when `err` is not nil. [must.go:NoError]

## Invariants
- The panic value is an error that wraps the original, so `errors.Is` works after `recover`. [must.go:Value] [must.go:NoError]

## Side Effects
- Panics on error, so do not use it on request paths. [must.go:Value] [must.go:NoError]

## Verification
- Run from the `types` directory: `go test ./must`
