# sets

## Overview
A generic set with the usual set operations, plus a mutex-guarded variant for concurrent use.

See the [README](./README.md) for examples.

## Interface
- `New`, `From` and `Of` create a `Set`. [sets.go:New] [sets.go:From] [sets.go:Of] [sets.go:Set]
- Change a set with `Add`, `AddMany`, `Remove`, `RemoveMany` and `Clear`. [sets.go:Set.Add] [sets.go:Set.AddMany] [sets.go:Set.Remove] [sets.go:Set.RemoveMany] [sets.go:Set.Clear]
- Read a set with `Has`, `Len`, `IsEmpty`, `All`, `Values`, `Filter`, `Clone` and `String`. [sets.go:Set.Has] [sets.go:Set.Len] [sets.go:Set.IsEmpty] [sets.go:Set.All] [sets.go:Set.Values] [sets.go:Set.Filter] [sets.go:Set.Clone] [sets.go:Set.String]
- Combine sets with `Union`, `Intersection`, `Difference` and `SymmetricDifference`. [sets.go:Union] [sets.go:Intersection] [sets.go:Difference] [sets.go:SymmetricDifference]
- Compare sets with `Equal`, `IsSubset`, `IsSuperset`, `IsProperSubset`, `IsProperSuperset` and `IsDisjoint`. [sets.go:Equal] [sets.go:IsSubset] [sets.go:IsSuperset] [sets.go:IsProperSubset] [sets.go:IsProperSuperset] [sets.go:IsDisjoint]
- `Sorted(s)` returns ordered values; `Unique(vals)` removes duplicates from a slice. [sets.go:Sorted] [sets.go:Unique]
- `NewSync(s)` creates a `Sync` set, which has the `Set` methods except `Values` and `Filter`. [sync.go:NewSync] [sync.go:Sync]

## Invariants
- `Set` is not safe for concurrent use; `Sync` is. [sets.go:Set] [sync.go:Sync]
- Combining functions return a new set and never change their arguments. [sets.go:Union] [sets.go:Intersection] [sets.go:Difference]
- `All`, `Values` and `String` have no fixed order; use `Sorted` for stable output. [sets.go:Set.All] [sets.go:Set.Values] [sets.go:Set.String] [sets.go:Sorted]
- The zero values of `Set` and `Sync` are empty and ready to use. [sets.go:Set.Add] [sync.go:Sync]
- `NewSync` copies its input and `Sync.Clone` returns a snapshot, so neither shares state. [sync.go:NewSync] [sync.go:Sync.Clone]

## Side Effects
- `Add`, `Remove` and `Clear` change the set in place. [sets.go:Set.Add] [sets.go:Set.Remove] [sets.go:Set.Clear]
- Each `Sync` method holds a mutex while it runs. [sync.go:Sync.Add] [sync.go:Sync.All]

## Verification
- Run from the `types` directory: `go test ./sets`
