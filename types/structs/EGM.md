# structs

## Overview
Reflection helpers that clear struct fields, test for zero values and list method names. Used by [mock](../mock/EGM.md).

See the [README](./README.md) for examples.

## Interface
- `ZeroField(input, fields...)` clears every field with a given name, at any depth. [field.go:ZeroField]
- `ZeroPath(input, fieldPaths...)` clears fields at exact paths such as `Profile.Age`. [path.go:ZeroPath]
- `IsNilOrZero(x)` reports nil, typed nil or a zero value. [zero.go:IsNilOrZero]
- `GetMethodNames(v)` lists exported methods of the value's pointer type. [method.go:GetMethodNames]

## Invariants
- Pass a pointer (or a slice) so that fields can be set; a matching field that cannot be set is an error. [field.go:walkValue] [path.go:walkPathValue]
- `ZeroField` does not search map values and does not report names that match nothing. [field.go:walkValue]
- `ZeroPath` returns an error for an untyped nil input or a field that does not exist, and skips nil pointers. [path.go:ZeroPath] [path.go:walkPathValue]
- At least one field or path is required. [field.go:ZeroField] [path.go:ZeroPath]
- A non-nil empty slice or map is not zero for `IsNilOrZero`. [zero.go:IsNilOrZero]

## Side Effects
- `ZeroField` and `ZeroPath` change the input in place, and keep changes made before an error. [field.go:ZeroField] [path.go:ZeroPath]

## Verification
- Run from the `types` directory: `go test ./structs`
