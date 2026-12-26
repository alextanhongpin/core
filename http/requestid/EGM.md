# requestid

## Overview
Keeps a valid client ID or generates a new one, so logs can be linked. Built on [contextkey](../contextkey/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `Handler(h, key, fn)`: the middleware; `key` is the header name and `fn` generates IDs. [request_id.go:Handler]
- `Context`: the typed key that holds the ID. [context.go:Context]
- `Valid(id)` and `MaxLength` (128): the rule for accepted IDs. [request_id.go:Valid] [request_id.go:MaxLength]

## Invariants
- A client ID is kept only if it is 1 to 128 bytes of visible ASCII without spaces. [request_id.go:Valid]
- The result of `fn` is not validated, and `fn` must be safe for concurrent use. [request_id.go:Handler]
- Clients can choose any valid ID, so do not rely on IDs being unique or secret. [request_id.go:Handler]

## Side Effects
- Sets the ID on the response header, in the request context, and on a copy of the request headers. The caller's request is not changed. [request_id.go:Handler]

## Verification
- Run from the `http` directory: `go test ./requestid`
