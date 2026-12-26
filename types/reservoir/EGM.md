# reservoir

## Overview
Keeps a uniform random sample of fixed size from a stream of unknown length.

See the [README](./README.md) for examples.

## Interface
- `NewReservoirSampling[T](k)` creates a `ReservoirSampling` that keeps up to `k` items. [reservoir.go:NewReservoirSampling] [reservoir.go:ReservoirSampling]
- `ReservoirSampling.Add(v)` offers an item. [reservoir.go:ReservoirSampling.Add]
- `ReservoirSampling.Sample()` returns a copy of the sample; `ReservoirSampling.Count()` returns how many items were offered. [reservoir.go:ReservoirSampling.Sample] [reservoir.go:ReservoirSampling.Count]

## Invariants
- `k` must be positive, otherwise the constructor panics. [reservoir.go:NewReservoirSampling]
- After n items, each one is in the sample with probability min(k, n)/n. [reservoir.go:ReservoirSampling.Add]
- The sample has no meaningful order. [reservoir.go:ReservoirSampling.Sample]
- Not safe for concurrent use. [reservoir.go:ReservoirSampling]

## Side Effects
- `Add` changes the sampler in place and uses the global `math/rand/v2` source, so results cannot be seeded. [reservoir.go:ReservoirSampling.Add]

## Verification
- Run from the `types` directory: `go test ./reservoir`
