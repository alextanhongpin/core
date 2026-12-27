# number

## Overview
Clamps, range-checks, interpolates and rescales numbers of any integer or floating-point type.

See the [README](./README.md) for examples.

## Interface
- `Clip(lo, hi, v)` limits a value to a range; `InRange(lo, hi, v)` tests it. [number.go:Clip] [number.go:InRange]
- `Sign(v)` returns -1, 0 or 1. [number.go:Sign]
- `Lerp(a, b, t)` interpolates between two floats. [number.go:Lerp]
- `Map(v, inMin, inMax, outMin, outMax)` rescales between ranges; `Normalize(v, lo, hi)` rescales to 0..1. [number.go:Map] [number.go:Normalize]
- `Number` is the integer or float constraint. [number.go:Number]

## Invariants
- In `Clip` and `InRange` the value comes last, the bounds are inclusive, and they may be in either order. [number.go:Clip] [number.go:InRange]
- `Lerp`, `Map` and `Normalize` do not clamp their results. [number.go:Lerp] [number.go:Map] [number.go:Normalize]
- An empty input range returns `outMin` instead of dividing by zero. [number.go:Map]
- For NaN, `Clip` returns NaN, `InRange` returns false and `Sign` returns 0. [number.go:Clip] [number.go:InRange] [number.go:Sign]

## Side Effects
- None

## Verification
- Run from the `types` directory: `go test ./number`
