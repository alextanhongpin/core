# handler

## Overview
Gives controllers one place for decoding, responding and error handling. It wraps [request](../request/EGM.md), [response](../response/EGM.md) and [requestid](../requestid/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `BaseHandler`, with `WithLogger` and `Logger`: embed it in controllers. [base.go:BaseHandler] [base.go:BaseHandler.WithLogger] [base.go:BaseHandler.Logger]
- `ReadJSON(r, v)`: calls `request.DecodeJSON`. [base.go:BaseHandler.ReadJSON]
- `Next(w, r, err)`: logs the error and writes the error response. [base.go:BaseHandler.Next]
- `ErrorHandler` and `ErrorHandlerFunc`: adapt handlers that return an error. [base.go:BaseHandler.ErrorHandler] [base.go:BaseHandler.ErrorHandlerFunc]
- Response writers `JSON`, `Body`, `ErrorJSON`, `NoContent`, `WriteRawJSON` and `StreamJSON`. [base.go:BaseHandler.JSON] [base.go:BaseHandler.Body] [base.go:BaseHandler.ErrorJSON] [base.go:BaseHandler.NoContent] [utils.go:BaseHandler.WriteRawJSON] [utils.go:BaseHandler.StreamJSON]
- Parameter readers `QueryValue`, `PathValue`, `FormValue` and `Params`. [utils.go:BaseHandler.QueryValue] [utils.go:BaseHandler.PathValue] [utils.go:BaseHandler.FormValue] [utils.go:BaseHandler.Params]
- `ParsePaginationParams` returns `PaginationParams`; `ParseSortParams` returns `SortParams`. [utils.go:BaseHandler.ParsePaginationParams] [utils.go:PaginationParams] [utils.go:BaseHandler.ParseSortParams] [utils.go:SortParams]
- `GetRequestID` and `SetRequestID`: read and echo the request ID. [base.go:BaseHandler.GetRequestID] [base.go:BaseHandler.SetRequestID]
- Header helpers `SetCacheHeaders` and `SetContentType`. [utils.go:BaseHandler.SetCacheHeaders] [utils.go:BaseHandler.SetContentType]

## Invariants
- `Next` writes an error response, so return from the handler right after calling it. [base.go:BaseHandler.Next]
- `ErrorHandler` writes a response for any returned error, so do not return an error after writing one. [base.go:BaseHandler.ErrorHandlerFunc]
- `GetRequestID` prefers the context value and returns the `X-Request-ID` header only if it is valid. [base.go:BaseHandler.GetRequestID]
- The page limit is kept within 1 and `maxLimit`, and the page is clamped so the offset cannot overflow. [utils.go:BaseHandler.ParsePaginationParams]
- A sort field outside `allowedFields` becomes the default, also when the list is empty. The order is always `asc` or `desc`. [utils.go:BaseHandler.ParseSortParams]
- `Params` prefers the path value over the query value. [utils.go:BaseHandler.Params]

## Side Effects
- Writes status, headers and body to the response. [base.go:BaseHandler.Next] [base.go:BaseHandler.JSON]
- Logs errors if a logger is set: validation and request body errors as warnings, all others as errors. [base.go:BaseHandler.Next]
- `StreamJSON` sends the status and headers at once, so later errors cannot change them. [utils.go:BaseHandler.StreamJSON]

## Verification
- Run from the `http` directory: `go test ./handler`
