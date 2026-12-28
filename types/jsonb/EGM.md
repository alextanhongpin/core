# jsonb

## Overview
Gets, sets, deletes and transforms values inside decoded JSON (`map[string]any` and `[]any`) by path pattern.

See the [README](./README.md) for examples.

## Interface
- `Get(a, pattern)`, `Set(a, pattern, value)` and `Delete(a, pattern)` act on every match. [jsonb.go:Get] [jsonb.go:Set] [jsonb.go:Delete]
- `Reviver(a, fn)` visits every value and replaces it with what `fn` returns. [jsonb.go:Reviver]
- `Path` is a value's location, with `Match`, `String` and `Base`. [jsonb.go:Path] [jsonb.go:Path.Match] [jsonb.go:Path.String] [jsonb.go:Path.Base]
- `ErrSkip` stops a traversal, `ErrDelete` removes the visited value, `ErrType` reports a type mismatch. [jsonb.go:ErrSkip] [jsonb.go:ErrDelete] [jsonb.go:ErrType]

## Invariants
- In patterns, dots separate segments, `*` matches one whole segment and `[]` matches any array index. [jsonb.go:Path.Match] [jsonb.go:matchSegment]
- Children are visited before their parents, and the root last. [jsonb.go:Reviver]
- `Set` only replaces existing values, and the new value must have the same Go type (JSON numbers are `float64`). [jsonb.go:Set]
- The root value and elements of a root array cannot be deleted. [jsonb.go:Reviver]
- The value `fn` returns for the root is discarded. [jsonb.go:Reviver]
- Map keys are visited in random order, so `Get` results across keys are unordered. [jsonb.go:Get]

## Side Effects
- `Set`, `Delete` and `Reviver` change the input in place, without locking. `Get` writes every element back unchanged, so concurrent calls on the same data are a race too. [jsonb.go:Get] [jsonb.go:Set] [jsonb.go:Delete] [jsonb.go:Reviver]
- Changes made before an error or `ErrSkip` are kept, except deletions from an array that was still being visited. [jsonb.go:Reviver]

## Verification
- Run from the `types` directory: `go test ./jsonb`
