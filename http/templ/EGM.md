# templ

## Overview
Wraps `html/template` to build pages from a shared layout, read from any `fs.FS`.

Usage examples: [README.md](./README.md).

## Interface
- `Template`, with fields `FS`, `Funcs`, `HotReload` and `Patterns`. [templ.go:Template]
- `Template.Compile(patterns...)`: adds patterns, parses them and returns the template. [templ.go:Template.Compile]
- `Template.Execute` and `Template.ExecuteTemplate`: render the entry template or a named one. [templ.go:Template.Execute] [templ.go:Template.ExecuteTemplate]
- `Template.Clone()`: an uncompiled copy, for extending a layout. [templ.go:Template.Clone]

## Invariants
- `Compile` panics on a parse error, so call it at startup. [templ.go:Template.Compile]
- The first pattern must be a file name, not a glob, because it names the entry template. [templ.go:Template.compile]
- Without `HotReload`, rendering fails until `Compile` has been called. [templ.go:Template.template]
- `Compile` changes the template without a lock, so do not call it while rendering. [templ.go:Template.Compile]

## Side Effects
- Reads template files from `FS` on `Compile`, and on every render with `HotReload`. [templ.go:Template.compile] [templ.go:Template.template]
- Writes output directly to the given writer, so a failed render can leave partial output. [templ.go:Template.Execute]

## Verification
- Run from the `http` directory: `go test ./templ`
