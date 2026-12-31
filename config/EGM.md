# config

## Overview

Go module that fills a struct from `config.yaml`, `config.<environment>.yaml` and environment variables, checks it, and reports where each value came from. See [README.md](./README.md) for the tags.

## Interface

- `Loader{FS, Default, Selector, Lookup}` says where settings come from; `Load(dst)` fills a pointer to a struct. [config.go:Loader] [config.go:Loader.Load]
- `Validator` is an optional interface of `dst` for checks between settings. [config.go:Validator]
- `Result` and `Setting` list every setting with its value and source. [config.go:Result] [config.go:Setting]
- `None` is the text that turns a setting off. [config.go:None]

## Invariants

- Variables win over the file of the environment, which wins over `config.yaml`. [config.go:Loader.Load]
- `config.yaml` must have every setting. An unknown or repeated key, a wrong type, a key without a value and a second document are errors in every file; a file without content changes nothing. [config.go:Loader.read]
- No text is empty after loading, except for `none` where the tag allows it and an optional secret that is not set. A variable that is set to nothing is an error. [config.go:field.check] [config.go:field.fromEnvironment]
- A field that is in no file and has a variable is a secret. Its value is never in an error or in `Result`, and errors never quote a line of a file. They do quote other wrong values, also those from a file. [config.go:field.secret] [config.go:field.setting] [config.go:field.check]
- A mistake in the struct, such as a missing tag or two fields with one variable, is an error, not a panic. [config.go:fieldsOf]

## Side Effects

- Reads two files from the caller's `fs.FS`, and variables through `Lookup`. It changes only `dst`, also when it fails. [config.go:Loader.Load]

## Verification

- Run: `go test ./...` from `config/`
