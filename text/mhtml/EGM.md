# text/mhtml

## Overview

Go module that reads MHTML (RFC 2557) archives, such as pages saved by Chrome. It returns the page's metadata and, on request, one HTML document with its resources embedded. See [README.md](./README.md) for details.

## Interface

- `Read(r, body)` returns the HTML, the `Metadata` and an error. With `body` false it returns the metadata only. [mhtml.go:Read]
- `Metadata` holds the page's `URL`, `Title` and `Date`. [mhtml.go:Metadata]

## Invariants

- To read the body, the archive must be `multipart/related` with a boundary, and its root part must be `text/html`. [mhtml.go:Read]
- The root is the part named by the `start` parameter, or else the first part. [mhtml.go:readParts]
- References are replaced as plain text, longest first. Relative URLs are not resolved, and frames are embedded one level deep. [mhtml.go:inline] [mhtml.go:replacer]
- Inlining stops with `ErrTooLarge` beyond 64 MiB plus 8 times the decoded size, because each reference copies its part. [mhtml.go:inline] [mhtml.go:ErrTooLarge]
- The output is not sanitized; treat HTML from untrusted archives as unsafe. [mhtml.go:inline]

## Side Effects

- Reads from the caller's `io.Reader` and holds the decoded parts in memory, with no limit on the input size. It does no file or network access itself. [mhtml.go:Read] [mhtml.go:readParts]

## Verification

- Run: `go test ./...` from `text/mhtml/`
