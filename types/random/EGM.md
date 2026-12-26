# random

## Overview
Pseudo-random numbers, durations, strings and slice samples, seedable for repeatable tests. Not for secrets: use [safe](../safe/EGM.md) for those.

See the [README](./README.md) for examples.

## Interface
- `New()` returns a randomly seeded `RNG`; `RNG.WithSeed` and `RNG.WithSeeds` return repeatable ones. [rng.go:New] [rng.go:RNG] [rng.go:RNG.WithSeed] [rng.go:RNG.WithSeeds]
- Numbers and durations: `Duration`, `DurationBetween`, `IntBetween`, `FloatBetween`, `BoolWithProbability`, as functions and `RNG` methods. [random.go:Duration] [random.go:DurationBetween] [random.go:IntBetween] [random.go:FloatBetween] [random.go:BoolWithProbability]
- `Int`, `Float` and `Bool` exist only as `RNG` methods. [rng.go:RNG.Int] [rng.go:RNG.Float] [rng.go:RNG.Bool]
- Strings: `String`, `AlphaNumeric` and `Hex`, as functions and `RNG` methods. [random.go:String] [random.go:AlphaNumeric] [random.go:Hex]
- Slices: `Choice`, `Choices` (with replacement), `Sample` (without) and `Shuffle`. [random.go:Choice] [random.go:Choices] [random.go:Sample] [random.go:Shuffle]
- `ChoiceWithRNG`, `ChoicesWithRNG`, `SampleWithRNG` and `ShuffleWithRNG` take an explicit `RNG`. [random.go:ChoiceWithRNG] [random.go:ChoicesWithRNG] [random.go:SampleWithRNG] [random.go:ShuffleWithRNG]

## Invariants
- Not cryptographically secure; never use it for tokens or keys. [rng.go:RNG]
- Ranges include the minimum and exclude the maximum; an empty or reversed range returns the minimum. [rng.go:RNG.IntBetween] [rng.go:RNG.DurationBetween] [rng.go:RNG.FloatBetween]
- The same seed gives the same sequence. [rng.go:RNG.WithSeeds]
- `WithSeed` and `WithSeeds` return a new `RNG` and leave the receiver unchanged. [rng.go:RNG.WithSeed] [rng.go:RNG.WithSeeds]
- An `RNG` is safe for concurrent use, but must come from `New`, `WithSeed` or `WithSeeds`. [rng.go:RNG] [rng.go:New]

## Side Effects
- Package-level functions advance one shared generator. [random.go:rng]
- `Shuffle` and `ShuffleWithRNG` reorder the slice in place; `Sample` works on a copy. [random.go:ShuffleWithRNG] [random.go:SampleWithRNG]

## Verification
- Run from the `types` directory: `go test ./random`
