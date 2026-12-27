# list

## Overview
Generic slice helpers that the standard library lacks: mapping, filtering, reducing, grouping and deduplication by key.

See the [README](./README.md) for examples.

## Interface
- `Map` and `MapError` transform each element. [list.go:Map] [list.go:MapError]
- `Filter` and `Partition` select elements by predicate. [list.go:Filter] [list.go:Partition]
- `FlatMap`, `Reduce` and `Sum` combine elements. [list.go:FlatMap] [list.go:Reduce] [list.go:Sum]
- `GroupBy` and `UniqueFunc` work by key. [list.go:GroupBy] [list.go:UniqueFunc]

## Invariants
- Functions build new results and never change the input slice. [list.go:Map] [list.go:Filter] [list.go:UniqueFunc]
- Element order is preserved, including within groups and partitions. [list.go:GroupBy] [list.go:Partition]
- `MapError` stops at the first error and returns a nil slice. [list.go:MapError]
- `UniqueFunc` keeps the first element for each key. [list.go:UniqueFunc]
- `Map` and `UniqueFunc` return nil only for nil input; `Filter` returns nil when nothing matches. [list.go:Map] [list.go:UniqueFunc] [list.go:Filter]
- Integer sums wrap on overflow. [list.go:Sum]

## Side Effects
- None

## Verification
- Run from the `types` directory: `go test ./list`
