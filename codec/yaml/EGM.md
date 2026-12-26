# codec/yaml

## Overview

Go module that loads a YAML file, resolves its `!include` and `"!merge"` directives, and decodes the result. See [README.md](./README.md) for the directive syntax.

## Interface

- `LoadExtendedYAML(filename, out)` loads a file from disk; includes may only reach its directory and below. [yaml.go:LoadExtendedYAML]
- `Load(fsys, name, out)` does the same within any `fs.FS`. [yaml.go:Load]
- `ErrPathEscape` is returned for a directive path that is absolute or leaves the root. [yaml.go:ErrPathEscape]

## Invariants

- Directive paths are relative to the file that contains them and must stay inside the root. [yaml.go:loader.include] [yaml.go:loader.load]
- Include cycles, nesting of 100 levels and more than 1000 file loads are errors. [yaml.go:maxDepth] [yaml.go:maxFiles] [yaml.go:loader.load]
- Each file must hold exactly one non-empty YAML document. [yaml.go:loader.load]
- Merges are shallow and follow source order; later values win. A repeated ordinary key is an error. [yaml.go:loader.resolve]
- Multiple includes must all be mappings or all be sequences. [yaml.go:combine]

## Side Effects

- Reads files. `LoadExtendedYAML` opens the directory with `os.OpenRoot`, so symlinks cannot leave it. [yaml.go:LoadExtendedYAML] [yaml.go:loader.load]
- Decodes into the caller's `out` value. [yaml.go:Load]

## Verification

- Run: `go test ./...` from `codec/yaml/`
