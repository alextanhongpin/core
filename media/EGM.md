# media

## Overview

Go module that loads media, identifies it from its bytes, checks it against limits, and converts it to standard formats. It suits uploads and input for multimodal models. See [README.md](./README.md) for usage and the list of formats.

## Interface

- `Parse(data)` and `ParseNamed(data, name)` identify bytes and return a `Media`. [media.go:Parse] [media.go:ParseNamed]
- `Media` gives access through `Info`, `Bytes`, `Reader`, `WriteTo`, `Base64` and `DataURI`. [media.go:Media.Info] [media.go:Media.Bytes] [media.go:Media.Reader] [media.go:Media.WriteTo] [media.go:Media.Base64] [media.go:Media.DataURI]
- `Loader` retrieves, identifies and checks media: `Load` (http, https or data URI), `Read`, `ReadNamed` and `ReadFile`. [loader.go:Loader.Load] [loader.go:Loader.Read] [loader.go:Loader.ReadNamed] [loader.go:Loader.ReadFile]
- `Policy.Validate(info)` checks types, image size, audio duration and page count. [policy.go:Policy.Validate]
- `NewClient()` returns an HTTP client that refuses non-public addresses. [client.go:NewClient]
- `NormalizeImage(m, opts)` returns an upright JPEG or PNG; `NormalizeAudio(ctx, m, opts)` returns 16-bit PCM WAV. [normalize_image.go:NormalizeImage] [normalize_audio.go:NormalizeAudio]
- `ExtractText(ctx, m, opts)` returns the text of text files, DOCX, PPTX and PDF. [text.go:ExtractText]
- Errors: `ErrUnsupported`, `ErrMalformed`, `ErrTooLarge`, `ErrRejected`, `ErrEncrypted`, `ErrInvalidRef`, `ErrBlockedAddress`, and `StatusError` for non-200 responses. [media.go:ErrUnsupported] [media.go:ErrMalformed] [media.go:ErrTooLarge] [media.go:ErrRejected] [media.go:ErrEncrypted] [media.go:ErrInvalidRef] [media.go:ErrBlockedAddress] [loader.go:StatusError]

## Invariants

- The type comes from the bytes. File names and declared types only tell text formats apart. [media.go:identify] [media.go:ParseNamed]
- `Media` keeps the caller's slice without copying, so the bytes must not be changed after `Parse` or through `Bytes`. [media.go:Parse] [media.go:Media.Bytes]
- `Parse` checks headers and framing only; the content may still fail to decode. [media.go:Parse]
- `Loader` input is limited to `MaxBytes`, or 20 MiB by default. [loader.go:DefaultMaxBytes] [loader.go:Loader.maxBytes]
- `Loader.Load` never opens local files, so its reference may come from an untrusted caller. [loader.go:Loader.Load]
- The default client checks the resolved address of every connection, follows at most 5 redirects, and refuses redirects from https to http. A custom `Loader.Client` must provide its own protection. [client.go:denyNonPublic] [client.go:checkRedirect] [loader.go:Loader]
- The zero `Policy` accepts every supported type, including HTML. Audio of unknown duration and PDFs of unknown page count are rejected when a limit is set. [policy.go:Policy] [policy.go:Policy.Validate]
- Limits apply before or during decoding: image pixels, audio duration, extracted text, 64 MiB of document data that this package decompresses, and about a million objects from compressed PDF object streams. `pdftotext` decompresses PDFs itself; only its output is limited. [normalize_image.go:DefaultMaxPixels] [normalize_audio.go:AudioOptions] [text.go:DefaultMaxTextBytes] [document.go:maxInflated] [document.go:maxPDFObjects]
- The default client ignores proxy settings and has a 30-second timeout. [client.go:NewClient]
- `ffmpeg` is always told the input format, so it cannot treat the input as a playlist that refers to other files. [normalize_audio.go:demuxers]

## Side Effects

- `Loader.Load` makes an HTTP GET request for http and https references. [loader.go:Loader.loadHTTP]
- `Loader.ReadFile` reads from the given `fs.FS`. [loader.go:Loader.ReadFile]
- `NormalizeAudio` writes a temporary file, runs `ffmpeg` on it and removes it afterwards. [normalize_audio.go:NormalizeAudio] [tool.go:runTool]
- `ExtractText` runs `pdftotext` for PDFs only. [text.go:pdfText] [tool.go:runTool]

## Verification

- Run: `go test ./...` from `media/`. Tests that need `ffmpeg` or `pdftotext` are skipped if it is not installed.
