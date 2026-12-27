# contextkey

## Overview
Provides generic keys for storing typed values in a `context.Context`. Used by [auth](../auth/EGM.md), [clientip](../clientip/EGM.md) and [requestid](../requestid/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `New[T](name) *Key[T]`: creates a key. [contextkey.go:New] [contextkey.go:Key]
- `Key.WithValue` and `Key.WithValueNX`: store a value; `WithValueNX` keeps an existing one and returns false. [contextkey.go:Key.WithValue] [contextkey.go:Key.WithValueNX]
- `Key.Value` and `Key.MustValue`: read a value; `MustValue` panics if it is missing. [contextkey.go:Key.Value] [contextkey.go:Key.MustValue]
- `Key.String`: returns the name, for debugging. [contextkey.go:Key.String]
- `ErrNotFound`: wrapped by the `MustValue` panic. [contextkey.go:ErrNotFound]

## Invariants
- Keys are compared by pointer, so two keys with the same name and type are still different. Create each key once and share it. [contextkey.go:New] [contextkey.go:Key]

## Side Effects
None

## Verification
- Run from the `http` directory: `go test ./contextkey`
