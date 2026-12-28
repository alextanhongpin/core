# dump

## Overview
Pretty-prints Go values with indentation, for debugging and readable test output.

See the [README](./README.md) for examples.

## Interface
- `Dump(v) []byte` and `SDump(v) string` return the formatted value. [dump.go:Dump] [dump.go:SDump]
- `FPrettyPrint(w, v)` writes to a writer; `PrettyPrint(v)` writes to standard output. [dump.go:FPrettyPrint] [dump.go:PrettyPrint]
- `Dumper` lets a type supply its own output, for example to redact secrets. [dump.go:Dumper]

## Invariants
- Output always ends with a newline. [dump.go:FPrettyPrint]
- Unexported struct fields are skipped. [dump.go:printRecursive]
- Cycles through pointers, maps and slices print a marker instead of recursing forever. [dump.go:printRecursive]
- `Dump` is used for values and map keys, with a value or a pointer receiver, but not for fields inside a map key. [dump.go:asDumper] [dump.go:formatKey]
- Nil pointers print `nil` without calling `Dump` on them. [dump.go:printRecursive]
- Map keys of string, integer and float kinds are sorted; other key kinds print in random order. [dump.go:printRecursive]

## Side Effects
- `PrettyPrint` writes to `os.Stdout`. [dump.go:PrettyPrint]
- Write errors from the given writer are ignored. [dump.go:FPrettyPrint]

## Verification
- Run from the `types` directory: `go test ./dump`
