# markdown

## Overview
Reads and writes Markdown files with YAML frontmatter, and caches generated content in such a file with a time to live. `Loader` works with [useragent](../useragent/EGM.md)'s `Loader` as its content.

See the [README](./README.md) for examples.

## Interface
- `Write`, `WriteString` and `WriteFrontmatter` write metadata and body. [frontmatter.go:Write] [frontmatter.go:WriteString] [frontmatter.go:WriteFrontmatter]
- `ParseFrontmatter[T](r)` returns the metadata and a reader for the body. [frontmatter.go:ParseFrontmatter]
- `ErrUnterminated` reports a missing closing delimiter. [frontmatter.go:ErrUnterminated]
- `Content` combines `io.WriterTo` (produce the body) and `io.ReaderFrom` (receive it). [markdown.go:Content]
- `NewLoader(path, meta, ttl, content)` creates a file-backed `Loader`. [markdown.go:NewLoader] [markdown.go:Loader]
- `Loader.Load()`, `Loader.Save()` and `Loader.Sync()` read, regenerate, and refresh periodically. [markdown.go:Loader.Load] [markdown.go:Loader.Save] [markdown.go:Loader.Sync]

## Invariants
- Input without frontmatter returns the zero metadata and the full body, not an error. [frontmatter.go:ParseFrontmatter]
- The loader owns the `created_at` metadata key and overwrites any configured value. [markdown.go:Loader.save]
- A file without a readable `created_at` never expires. [markdown.go:Loader.expired]
- A TTL of zero or less regenerates on every `Load`, and makes `Sync` panic. [markdown.go:NewLoader] [markdown.go:Loader.Sync]
- `Load` and `Save` hold the loader's mutex while calling `Content`, so `Content` must not call back into the loader. [markdown.go:Loader.Load] [markdown.go:Loader.Save]
- If `Content.WriteTo` fails, the existing file is not touched. If writing to disk fails, the file is removed. A crash during the write can still leave a partial file. [markdown.go:Loader.save]

## Side Effects
- Holds the generated body in memory, creates parent directories, then truncates and rewrites the file. [markdown.go:Loader.save]
- `Sync` starts a goroutine and logs errors with the default `slog` logger; call the returned function to stop it and wait. [markdown.go:Loader.Sync]

## Verification
- Run from the `types` directory: `go test ./markdown`
