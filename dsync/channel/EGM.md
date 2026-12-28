# channel

## Overview
A small broadcast log on Redis streams. Every reader sees every entry and remembers its own position. It is not a work queue: use Redis consumer groups when one worker should handle each message.

Usage examples and configuration tables are in the hand-written [README](./README.md).

## Interface
- `New`, `MustNew`: wrap a caller-owned `*redis.Client`. [channel.go:New] [channel.go:MustNew]
- `Channel.Send`: append a payload to a stream. [channel.go:Channel.Send]
- `Channel.RecvAfter`: return the first entry after a cursor. `block < 0` does not wait, `0` waits until the context ends, `> 0` waits at most that long. [channel.go:Channel.RecvAfter]
- `Channel.Recv`: wait for the next new entry and return only its payload. [channel.go:Channel.Recv]
- `Channel.Trim`, `Channel.Close`: keep the newest entries, or delete the stream. [channel.go:Channel.Trim] [channel.go:Channel.Close]
- `Message{ID, Value}`: one entry; `ID` is the next cursor. [channel.go:Message]
- Errors: `ErrInvalidArgument`, `ErrMalformedEntry`; `redis.Nil` when a wait ends without an entry. [channel.go:ErrInvalidArgument] [channel.go:ErrMalformedEntry] [channel.go:Channel.RecvAfter]

## Invariants
- The payload lives in the stream field `data`; an entry without it gives `ErrMalformedEntry` with the ID set, so readers can skip it. [channel.go:dataKey] [channel.go:Channel.RecvAfter]
- The cursor `$` is resolved to an ID once per call, so polling does not skip entries. [channel.go:Channel.RecvAfter]
- Calling `Recv` in a loop can miss entries sent between calls; use `RecvAfter` to read all of them. [channel.go:Channel.Recv]
- Waiting reads use `BLOCK 100` (never `BLOCK 0`). Redis can take up to 200 ms to end such a read, so cancellation is noticed within about 200 ms. [channel.go:pollInterval] [channel.go:Channel.RecvAfter]

## Side Effects
- `Send` runs `XADD`. The stream grows until `Trim` or `Close`. [channel.go:Channel.Send]
- `Trim` runs `XTRIM MAXLEN`. [channel.go:Channel.Trim]
- `Close` deletes the stream for all readers and does not close the client or wake blocked readers. [channel.go:Channel.Close]
- Receiving runs `XREAD` (and `XREVRANGE` for `$`) and removes nothing. [channel.go:Channel.RecvAfter]

## Verification
- Run: `go test ./...` in this directory. Needs Docker: tests start a Redis container.
