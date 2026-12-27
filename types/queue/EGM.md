# queue

## Overview
A generic priority queue that can keep only the highest-priority items.

See the [README](./README.md) for examples.

## Interface
- `Orderable[T]` requires `Less(other T) bool`. [queue.go:Orderable]
- `NewPriorityQueue[T]()` returns an empty `PriorityQueue`; the zero value also works. [queue.go:NewPriorityQueue] [queue.go:PriorityQueue]
- `PriorityQueue.Push`, `PriorityQueue.Pop` and `PriorityQueue.Peek` add, remove and inspect items. [queue.go:PriorityQueue.Push] [queue.go:PriorityQueue.Pop] [queue.go:PriorityQueue.Peek]
- `PriorityQueue.Len` and `PriorityQueue.Slice` return the size and an ascending copy. [queue.go:PriorityQueue.Len] [queue.go:PriorityQueue.Slice]
- The `TopK` field limits how many items are kept. [queue.go:PriorityQueue]

## Invariants
- `Pop` and `Peek` return the lowest item according to `Less`, with false when empty. [queue.go:PriorityQueue.Pop] [queue.go:PriorityQueue.Peek]
- When `TopK` is positive, `Push` drops the lowest items and keeps the highest `TopK`. [queue.go:PriorityQueue.Push]
- `TopK` is applied only during `Push`; lowering it does not shrink the queue at once. [queue.go:PriorityQueue.Push]
- Not safe for concurrent use. [queue.go:PriorityQueue]

## Side Effects
- `Push` and `Pop` change the queue in place. [queue.go:PriorityQueue.Push] [queue.go:PriorityQueue.Pop]

## Verification
- Run from the `types` directory: `go test ./queue`
