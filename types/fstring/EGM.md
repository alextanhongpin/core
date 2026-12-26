# fstring

## Overview
Typed string templates: a `text/template` source paired with the Go type of its data.

See the [README](./README.md) for examples.

## Interface
- `FString[T]` is the template source as a string type. [fstring.go:FString]
- `FString.Format(v)` renders the template; `FString.FormatFunc(v, fm)` also makes functions available. [fstring.go:FString.Format] [fstring.go:FString.FormatFunc]
- `FString.String()` and `FString.Bytes()` return the unrendered source. [fstring.go:FString.String] [fstring.go:FString.Bytes]
- `ReadFile[T](path)` loads a template source from disk. [fstring.go:ReadFile]
- `FuncMap` provides the `json` and `parse_json` template functions. [fstring.go:FuncMap]

## Invariants
- `Format` provides no extra functions; pass `FuncMap` to `FormatFunc` to use `json` or `parse_json`. [fstring.go:FString.Format] [fstring.go:FuncMap]
- On a parse or execution error the output is empty, never partial. [fstring.go:FString.FormatFunc]
- The template is parsed on every call, so syntax errors appear only when formatting. [fstring.go:FString.FormatFunc] [fstring.go:ReadFile]
- Output is not HTML-escaped, because the package uses `text/template`. [fstring.go:FString.FormatFunc]

## Side Effects
- `ReadFile` reads from disk. [fstring.go:ReadFile]

## Verification
- Run from the `types` directory: `go test ./fstring`
