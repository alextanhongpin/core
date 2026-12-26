# ahocorasick

## Overview
Finds many byte patterns in one pass over a text, using a precompiled Aho-Corasick automaton.

See the [README](./README.md) for examples.

## Interface
- `NewMatcher(patterns [][]byte) *Matcher` compiles the patterns. [ahocorasick.go:NewMatcher]
- `Matcher.FindAll(text) []Match` returns every match, including overlapping ones. [ahocorasick.go:Matcher.FindAll]
- `Matcher.MatchFunc(text, fn)` streams matches; returning false from `fn` stops the scan. [ahocorasick.go:Matcher.MatchFunc]
- `Match` holds `Start`, `End` (exclusive) and `PatternIndex`. [ahocorasick.go:Match]

## Invariants
- Matches are ordered by `End`, then longest first, then by pattern index. [ahocorasick.go:Matcher.MatchFunc]
- Empty patterns never match but keep their index, so `PatternIndex` always refers to the input slice. [ahocorasick.go:NewMatcher]
- A `Matcher` does not change after construction, so it is safe for concurrent use. [ahocorasick.go:Matcher.MatchFunc]
- Matching is on exact bytes; there is no case folding. [ahocorasick.go:Matcher.MatchFunc]

## Side Effects
- Allocates a 1 KiB transition row per trie node, about one node per pattern byte. [ahocorasick.go:Matcher.addState]

## Verification
- Run from the `types` directory: `go test ./ahocorasick`
