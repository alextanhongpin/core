# request

## Overview
Decodes and validates request bodies, and converts query, path, form and header values. Used by [handler](../handler/EGM.md) and [webhook](../webhook/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `DecodeJSON(r, v, opts...)` and `Parse[T](r, opts...)`: decode a JSON body. [request.go:DecodeJSON] [reader.go:Parse]
- Options `WithMaxBodySize` and `WithRequired`, of type `DecodeOption` (sets `DecodeOptions`); the default limit is `MaxBodySize` (10 MiB). [request.go:DecodeOption] [request.go:DecodeOptions] [request.go:WithMaxBodySize] [request.go:WithRequired] [request.go:MaxBodySize]
- `DecodeForm` and `DecodeQuery`: bind values to struct fields tagged `form` or `json`. [request.go:DecodeForm] [request.go:DecodeQuery]
- `Read(r)` and `Clone(r)`: buffer the body so it can be read again. [reader.go:Read] [reader.go:Clone]
- `QueryValue`, `QueryValues`, `PathValue`, `FormValue` and `HeaderValue`: return a `Value`, or a `[]Value` for `QueryValues`. [value.go:QueryValue] [value.go:QueryValues] [value.go:PathValue] [value.go:FormValue] [value.go:HeaderValue]
- `Value`: a string with helper methods. [value.go:Value]
- Number and bool methods of `Value`: `Int`, `Int32`, `Int64`, `Float64` (each also with the suffixes `Or`, `Range` and `RangeOr`), `Bool` and `BoolOr`. [value.go:Value.IntOr] [value.go:Value.IntRange] [value.go:Value.IntRangeOr] [value.go:Value.BoolOr]
- Text methods of `Value`: `String`, `StringOr`, `Trim`, `Lower`, `Upper`, `Split`, `CSV`, `FromBase64` and `ToBase64`. [value.go:Value.StringOr] [value.go:Value.Split] [value.go:Value.CSV] [value.go:Value.FromBase64]
- Time and URL methods of `Value`: `Time`, `TimeOr`, `RFC3339`, `Date` and `URL`. [value.go:Value.Time] [value.go:Value.RFC3339] [value.go:Value.Date] [value.go:Value.URL]
- Checks on `Value`: `IsEmpty`, `Required`, `Length`, `Email`, `Contains`, `HasPrefix`, `HasSuffix`, `Match`, `InSlice` and `InSliceOr`. [value.go:Value.IsEmpty] [value.go:Value.Required] [value.go:Value.Length] [value.go:Value.Email] [value.go:Value.Match] [value.go:Value.InSlice]
- `BodyError.StatusCode()`: 413 for a body that is too large, otherwise 400, or 500 for an invalid destination. `DecodeForm` gives 413 only for a limit set with `http.MaxBytesReader`; the 10 MB form limit of `net/http` gives 400. [request.go:BodyError.StatusCode]
- `FieldError`: a form or query value that does not fit its field; `Map()` makes it a validation error. [request.go:FieldError] [request.go:FieldError.Map]
- Errors `BodyError`, `ErrInvalidJSON`, `ErrInvalidFormData`, `ErrBodyTooLarge` and `ErrEmptyBody`. [request.go:BodyError] [request.go:ErrInvalidJSON] [request.go:ErrInvalidFormData] [request.go:ErrBodyTooLarge] [request.go:ErrEmptyBody]

## Invariants
- `Bind(r)` and then `Validate()` run after JSON decoding if the target has them, even for an empty body. [request.go:DecodeJSON]
- Form and query decoding call only `Validate()`, not `Bind`. The target must be a pointer to a struct. [request.go:bindFormToStruct]
- After a body over the limit, `r.Body` still gives the complete original stream. This does not hold if an outer `http.MaxBytesReader` ended the read. [request.go:readAtMost]
- `DecodeForm` does not parse multipart bodies, and also binds URL query values. Only the first value of a repeated parameter is used; a `[]string` is split on commas, and other slice types are left unset without an error. [request.go:DecodeForm] [request.go:setFieldValue]
- Numbers that do not fit the field or type are errors; they never wrap. [request.go:setFieldValue] [value.go:Value.parseInt]
- `Int`, `Bool` and similar methods return the zero value for invalid input. `Float64` can also return `NaN` or `±Inf`; `Float64Or` and `Float64Range` reject them. The `Or` variants keep an explicit `0`. [value.go:Value.Int] [value.go:Value.IntOr] [value.go:Value.Float64]
- `Time` returns the zero time and no error for an empty value; `TimeOr` returns its default for an empty or invalid one. [value.go:Value.Time] [value.go:Value.TimeOr]

## Side Effects
- Reads the whole body into memory and replaces `r.Body` with a buffered copy. [request.go:readAtMost]
- `DecodeForm` and `FormValue` parse the form, which consumes a form-encoded body. [request.go:DecodeForm] [value.go:FormValue]
- `BodyError` can hold the raw request body, so take care when logging it. [request.go:BodyError.Body]

## Verification
- Run from the `http` directory: `go test ./request`
