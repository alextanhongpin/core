# anomaly

## Overview
Scores unusual activity in a stream with fixed memory: `Burst` for keys that suddenly occur more often, `Rarity` for actions that are unusual for an actor. The caller compares the score with its own threshold.

See the [README](./README.md) for examples.

## Interface
- `NewBurst(cfg) (*Burst, error)` and `BurstConfig` (`Window`, `Alpha`, `Floor`, `Width`, `Depth`, `Now`). [burst.go:NewBurst] [burst.go:BurstConfig]
- `Burst.Add(key) float64` counts the key and returns how many standard deviations it is above its baseline. [burst.go:Burst.Add]
- `NewRarity(cfg) (*Rarity, error)` and `RarityConfig` (`History`, `Width`, `Depth`). [rarity.go:NewRarity] [rarity.go:RarityConfig]
- `Rarity.Add(actor, action) float64` returns the surprisal in bits, then counts the event. [rarity.go:Rarity.Add]

## Invariants
- Zero config fields mean defaults; negative sizes and out-of-range values return an error. [sketch.go:sketchSize] [burst.go:NewBurst] [rarity.go:NewRarity]
- `Burst.Add` returns 0 until the first window has completed. [burst.go:Burst.Add]
- Scores are never negative. [burst.go:Burst.Add] [rarity.go:Rarity.Add]
- Counts are approximate: hash collisions can raise an estimate but never lower it below the recorded count. [sketch.go:sketch.estimate]
- `Burst` and `Rarity` hold a mutex while updating and are safe for concurrent use. [burst.go:Burst] [rarity.go:Rarity]
- `Rarity` halves all counts after `History` events, so old behavior fades. [rarity.go:Rarity.Add]

## Side Effects
- Every `Add` changes the in-memory sketches; state is not persisted or shared between processes. [burst.go:Burst.Add] [rarity.go:Rarity.Add]
- `Burst` reads the clock through `BurstConfig.Now`, which defaults to `time.Now`. [burst.go:NewBurst]
- Hash seeds are random per instance. [burst.go:NewBurst] [rarity.go:NewRarity]

## Verification
- Run from the `types` directory: `go test ./anomaly`
