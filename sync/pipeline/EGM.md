# pipeline

## Overview
Builds processing chains from channels. Each stage closes its output when its input closes. Most stages can only be stopped that way; the `Ctx` variants also stop on cancellation.

For installation and examples, see the [README](./README.md).

## Interface
- Sources, which stop on `ctx`: `SourceChan`, `SourceIter`, `SourceSlice`. [source.go:SourceChan] [source.go:SourceIter] [source.go:SourceSlice]
- Transform with one or `n` workers: `Pipe`, `PipeCtx`, `PipeN`, `PipeNCtx`. Returning false drops the item. [pipeline.go:Pipe] [pipeline.go:PipeCtx] [pipeline.go:PipeN] [pipeline.go:PipeNCtx]
- Transform with up to `n` concurrent calls: `Semaphore`, `SemaphoreCtx`. [pipeline.go:Semaphore] [pipeline.go:SemaphoreCtx]
- Group by size or time: `Batch`, `BatchCtx`. [pipeline.go:Batch] [pipeline.go:BatchCtx]
- Remove duplicates: `Dedup`, `DedupFunc`. [pipeline.go:Dedup] [pipeline.go:DedupFunc]
- Flow control: `Buffer`, `RateLimit`, `Debounce`. [pipeline.go:Buffer] [pipeline.go:RateLimit] [pipeline.go:Debounce]
- Split and join: `FanOut`, `FanIn`, `Tee`, `TeeCtx`, `Merge`. [pipeline.go:FanOut] [pipeline.go:FanIn] [pipeline.go:Tee] [pipeline.go:TeeCtx] [pipeline.go:Merge]
- Sinks: `Reduce`, `Collect`, `Sink`, `Flush`, `Count`. [sink.go:Reduce] [sink.go:Collect] [sink.go:Sink] [sink.go:Flush] [sink.go:Count]
- `SafeClose(ch)`: closes a channel and returns false instead of panicking. [pipeline.go:SafeClose]

## Invariants
- Drain every output until it is closed, or cancel a `Ctx` stage; otherwise the stage's goroutine blocks forever. [pipeline.go:Batch] [pipeline.go:Pipe] [pipeline.go:FanOut]
- Canceling `BatchCtx` discards a partly filled batch. [pipeline.go:BatchCtx]
- `FanOut` and `Tee` wait for slow outputs, which stalls the others. [pipeline.go:FanOut] [pipeline.go:Tee]
- `PipeN` and `Semaphore` can change the order. [pipeline.go:PipeN] [pipeline.go:SemaphoreCtx]
- `Dedup` and `DedupFunc` remember every key, so memory grows with distinct keys. [pipeline.go:Dedup] [pipeline.go:DedupFunc]
- `Debounce` emits the first item and drops the ones that follow within the duration; it is not a trailing debounce. [pipeline.go:Debounce]
- `Merge` combines values only when both sides happen to be ready, so its result depends on scheduling. [pipeline.go:Merge]
- If `Reduce` stops on an error, the caller must cancel the source and drain the input. [sink.go:Reduce]
- Invalid sizes, worker counts, capacities or rates panic. [pipeline.go:BatchCtx] [pipeline.go:Buffer] [pipeline.go:FanOut] [pipeline.go:PipeNCtx] [pipeline.go:RateLimit] [pipeline.go:SemaphoreCtx]

## Side Effects
- Sources and stages start goroutines that run until the input closes or, where supported, the context ends. [source.go:SourceChan] [pipeline.go:PipeNCtx] [pipeline.go:SemaphoreCtx]
- `Batch` uses a timer and `RateLimit` a ticker. [pipeline.go:BatchCtx] [pipeline.go:RateLimit]

## Verification
- Run from this directory: `go test ./...`
