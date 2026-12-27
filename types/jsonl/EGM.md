# jsonl

## Overview
Reads and appends typed values in JSON Lines files.

See the [README](./README.md) for examples.

## Interface
- `Open[T](path)` opens for reading and appending; `OpenFile[T](path, flag)` takes `os.OpenFile` flags. [jsonl.go:Open] [jsonl.go:OpenFile]
- `File[T]` embeds `*os.File`, so the caller closes it. [jsonl.go:File]
- `File.ReadLines()` returns an iterator and a function that reports its error. [jsonl.go:File.ReadLines]
- `File.Write(v)` writes one JSON line; `File.Remove()` deletes the file by name. [jsonl.go:File.Write] [jsonl.go:File.Remove]
- `Copy(from, to)` and `CopyFunc(from, to, keep)` copy records between files. [copy.go:Copy] [copy.go:CopyFunc]

## Invariants
- Call the error function after iterating; a decode error ends the loop silently. [jsonl.go:File.ReadLines]
- Each iteration starts from the beginning of the file and moves the shared file offset. [jsonl.go:File.ReadLines]
- `Write` goes to the end only when the file was opened with `os.O_APPEND`, as `Open` does. [jsonl.go:File.Write] [jsonl.go:Open]
- The source and destination of a copy must be different files. [copy.go:Copy] [copy.go:CopyFunc]

## Side Effects
- Opening creates missing parent directories; `Open` also creates the file. [jsonl.go:OpenFile] [jsonl.go:Open]
- Reads and writes disk without file locking or fsync. [jsonl.go:File.ReadLines] [jsonl.go:File.Write]
- `Remove` deletes the file but does not close it. [jsonl.go:File.Remove]
- A failed copy keeps the records already written. [copy.go:CopyFunc]

## Verification
- Run from the `types` directory: `go test ./jsonl`
