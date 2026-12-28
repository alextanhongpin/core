# response

## Overview
Writes consistent API responses and maps errors to HTTP statuses. Uses [request](../request/EGM.md) to recognize body errors. Used by [handler](../handler/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- Envelope types `Body[T]`, `Error` and `PageInfo`. [response.go:Body] [response.go:Error] [response.go:PageInfo]
- `JSON(w, data, code)` and `RawJSON(w, data, code)`. [encoder.go:JSON] [encoder.go:RawJSON]
- `ErrorJSON(w, err)`: maps an error to a status and error body. [encoder.go:ErrorJSON]
- `Text`, `HTML` and `NoContent`, and constants such as `ContentTypeJSON`. [encoder.go:Text] [encoder.go:HTML] [encoder.go:NoContent] [encoder.go:ContentTypeJSON]
- `SetCacheHeaders(w, maxAge)` and `SetSecurityHeaders(w)`. [encoder.go:SetCacheHeaders] [encoder.go:SetSecurityHeaders]
- `Read(*http.Response)`: reads a client response body and restores it. [reader.go:Read]
- `NewResponseWriterRecorder(w)`: records `StatusCode()` and, after `SetWriteBody(true)`, `Body()`. [response_writer.go:NewResponseWriterRecorder] [response_writer.go:ResponseWriterRecorder.StatusCode] [response_writer.go:ResponseWriterRecorder.SetWriteBody] [response_writer.go:ResponseWriterRecorder.Body]

## Invariants
- `JSON` encodes before it writes, so an encoding error gives a clean 500 instead of a partial body. [encoder.go:JSON]
- Validation errors (any error with a `Map()` method of a supported type) give 400, and `*cause.Error` gives its mapped status. [encoder.go:ErrorJSON]
- `*request.BodyError` gives 413 for a body that is too large 500 for an invalid decoding destination, and otherwise 400, without the error text. A form over the 10 MB limit of `net/http` gives 400, because `request.DecodeForm` does not report it as too large. [encoder.go:ErrorJSON] [encoder.go:bodyError]
- `Body.Data` is left out when it encodes as an empty value, so an empty list has no `data` key. [response.go:Body]
- Any other error gives a generic 500, and its text is never sent to the client. [encoder.go:ErrorJSON]
- A `code` of 0 means 200 in `JSON` and `RawJSON`, but not in `Text` and `HTML`. [encoder.go:JSON] [encoder.go:RawJSON] [encoder.go:Text] [encoder.go:HTML]
- `Read` has no size limit, so use it only for trusted responses. [reader.go:Read]
- The recorder ignores every `WriteHeader` call after the first. [response_writer.go:ResponseWriterRecorder.WriteHeader]

## Side Effects
- Writes status, headers and body to the response. [encoder.go:JSON]
- Logs encoding and write failures to `slog.Default()`. [encoder.go:JSON] [encoder.go:RawJSON]
- `Read` replaces the body of the response with a buffered copy. [reader.go:Read]

## Verification
- Run from the `http` directory: `go test ./response`
