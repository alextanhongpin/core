# flock

## Overview
Returns a file if it exists; otherwise one process generates it under a lock and publishes it by atomic rename.

For installation and examples, see the [README](./README.md).

## Interface
- `FS`: the zero value is ready to use. [flock.go:FS]
- `ReadOrWrite(name, fn)`: returns the file content, calling `fn` to generate it if the file is absent. [flock.go:FS.ReadOrWrite]
- `ErrLocked`: another caller is generating the file. [flock.go:ErrLocked]

## Invariants
- The lock does not block: contention returns `ErrLocked` at once. [flock.go:FS.ReadOrWrite]
- All writers must use the same path and leave the `.lock` file in place. [flock.go:FS]
- `fn` must not call `ReadOrWrite` for the same path. [flock.go:FS.ReadOrWrite]
- Readers see only complete files, and failed generation leaves the destination absent. Surviving a power loss is not guaranteed. [flock.go:FS.ReadOrWrite]

## Side Effects
- Creates `<name>.lock` and does not remove it. [flock.go:FS.ReadOrWrite]
- Takes a `flock(2)` lock while `fn` runs. [flock.go:FS.ReadOrWrite]
- Writes a temporary file in the same directory, then renames it to `name` with mode 0644. [flock.go:FS.ReadOrWrite]

## Verification
- Run from this directory: `go test ./...`
