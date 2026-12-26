# dags

## Overview
Represents a directed graph as an adjacency map and orders its vertices by dependency.

See the [README](./README.md) for examples.

## Interface
- `Graph[T cmp.Ordered]` is `map[T][]T`: each key lists the vertices it points to. [dag.go:Graph]
- `Graph.AddEdge(from, to)` adds an edge and both vertices. [dag.go:Graph.AddEdge]
- `Graph.TopologicalSort() ([]T, error)` returns vertices so that every edge points forward. [dag.go:Graph.TopologicalSort]
- `Graph.Invert()` returns a new graph with the edges reversed. [dag.go:Graph.Invert]
- `Graph.Vertices()` returns all vertices in ascending order. [dag.go:Graph.Vertices]
- `ErrCycle` reports a cycle. [dag.go:ErrCycle]

## Invariants
- The graph must be created with `make` or a literal; `AddEdge` on a nil map panics. [dag.go:Graph] [dag.go:Graph.AddEdge]
- `AddEdge` does not reject cycles; only `TopologicalSort` detects them, including self-loops. [dag.go:Graph.AddEdge] [dag.go:Graph.TopologicalSort]
- The sort result is deterministic for the same graph and edge order. [dag.go:Graph.TopologicalSort]
- A vertex that appears only as an edge target still counts as a vertex. [dag.go:Graph.Vertices]

## Side Effects
- `AddEdge` changes the graph in place, without locking. [dag.go:Graph.AddEdge]

## Verification
- Run from the `types` directory: `go test ./dags`
