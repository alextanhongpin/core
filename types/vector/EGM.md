# vector

## Overview
Dot product, length and cosine similarity for dense `float64` vectors.

See the [README](./README.md) for examples.

## Interface
- `Vector` is `[]float64`. [vector.go:Vector]
- `Vector.Dot(o)`, `Vector.Magnitude()` and `Vector.CosineSimilarity(o)`. [vector.go:Vector.Dot] [vector.go:Vector.Magnitude] [vector.go:Vector.CosineSimilarity]

## Invariants
- Both vectors must have the same length, otherwise `Dot` and `CosineSimilarity` panic. [vector.go:Vector.Dot] [vector.go:Vector.CosineSimilarity]
- Cosine similarity is 0 when either vector has zero length (magnitude). [vector.go:Vector.CosineSimilarity]

## Side Effects
- None

## Verification
- Run from the `types` directory: `go test ./vector`
