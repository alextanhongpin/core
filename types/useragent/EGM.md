# useragent

## Overview
Downloads browser user-agent strings from useragentstring.com and holds them in memory. `Loader` can be cached on disk with [markdown](../markdown/EGM.md).

See the [README](./README.md) for examples.

## Interface
- `Fetch(ctx, client, browser)` downloads the strings for one browser. [useragent.go:Fetch]
- `Parse(r)` extracts strings from a listing page. [useragent.go:Parse]
- `NewLoader(browsers)` creates a `Loader`, whose `Client` field sets the HTTP client. [useragent.go:NewLoader] [useragent.go:Loader]
- `Loader.WriteTo` downloads and writes; `Loader.ReadFrom` reads lines back; `Loader.Load` returns the current list. [useragent.go:Loader.WriteTo] [useragent.go:Loader.ReadFrom] [useragent.go:Loader.Load]
- `Browsers` lists the names `Chrome`, `Edge`, `Firefox`, `InternetExplorer`, `Mozilla`, `Opera`, `OperaMini` and `Safari`. [useragent.go:Browsers] [useragent.go:Chrome] [useragent.go:Safari]

## Invariants
- `Load` returns nil until `ReadFrom` succeeds; `WriteTo` alone does not fill the loader. [useragent.go:Loader.Load] [useragent.go:Loader.WriteTo]
- A failed `ReadFrom` keeps the previous list. [useragent.go:Loader.ReadFrom]
- `Load` and `ReadFrom` are safe for concurrent use. [useragent.go:Loader]
- A page without an element with id `liste` gives an empty result, not an error. [useragent.go:Parse]
- `Fetch` returns an error for any status other than 200. [useragent.go:Fetch]

## Side Effects
- `Fetch` and `WriteTo` make HTTP GET requests over plain `http`, one per browser. [useragent.go:baseURL] [useragent.go:Fetch] [useragent.go:Loader.WriteTo]
- `WriteTo` cannot be cancelled by a context; set a timeout on `Client`. [useragent.go:Loader.WriteTo]

## Verification
- Run from the `types` directory: `go test ./useragent`
