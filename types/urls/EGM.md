# urls

## Overview
Normalizes, compares, scopes and hashes URLs, and extracts links from HTML.

See the [README](./README.md) for examples.

## Interface
- `Normalize(link)` returns the parsed URL in a standard form. [urls.go:Normalize]
- `IsEqual(a, b)` compares normalized forms; `Hash(u)` returns their hex SHA-256. [urls.go:IsEqual] [urls.go:Hash]
- `IsScopedDomain(root, u)` checks scheme and host; `IsScopedPrefix(root, u)` also checks the path. [urls.go:IsScopedDomain] [urls.go:IsScopedPrefix]
- `Extract(r)` returns the `href` values of `<a>` elements. [urls.go:Extract]

## Invariants
- Normalizing removes the query string, fragment, trailing slashes and default port, so URLs that differ only by query are equal. [urls.go:normalize] [urls.go:IsEqual]
- User information in a URL is kept, so it affects equality and hashes. [urls.go:normalize]
- A URL is not under itself, and `/path-is` is not under `/path`. [urls.go:IsScopedPrefix]
- A path with a `..` segment, percent-encoded or not, is not under any root. A backslash counts as a slash in this check. [urls.go:IsScopedPrefix] [urls.go:hasParentSegment]
- `IsEqual` returns false when either URL cannot be parsed. [urls.go:IsEqual]
- `Extract` decodes HTML entities but does not change values otherwise: relative and `mailto:` links are included, and read errors are not reported. [urls.go:Extract]
- Changing what `normalize` removes changes stored hashes. [urls.go:normalize] [urls.go:Hash]

## Side Effects
- `Extract` reads from the given reader; the package makes no network calls. [urls.go:Extract]

## Verification
- Run from the `types` directory: `go test ./urls`
