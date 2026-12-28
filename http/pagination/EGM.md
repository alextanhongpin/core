# pagination

## Overview
Validates page parameters, trims fetched rows into pages and encodes cursors. It does not query anything itself.

Usage examples: [README.md](./README.md).

## Interface
- `Cursor[T]`, `NewCursor` and `CursorFromString`: keyset parameters. [cursor.go:Cursor] [cursor.go:NewCursor] [cursor.go:CursorFromString]
- `Cursor.Limit`, `Cursor.Validate`, `Cursor.IsForward` and `Cursor.IsBackward`. [cursor.go:Cursor.Limit] [cursor.go:Cursor.Validate] [cursor.go:Cursor.IsForward] [cursor.go:Cursor.IsBackward]
- `Paginate` and `PaginateWithTotal`: build a `Pagination[T]` from fetched rows. [cursor.go:Paginate] [cursor.go:PaginateWithTotal] [cursor.go:Pagination]
- `BuildPageInfo`: creates a `PageInfo` with encoded cursors. [cursor.go:BuildPageInfo] [cursor.go:PageInfo]
- `EncodeCursor` and `DecodeCursor[T]`: base64url of JSON. [cursor.go:EncodeCursor] [cursor.go:DecodeCursor]
- `OffsetPagination`, `NewOffsetPagination` and its methods `Validate`, `TotalPages`, `HasNext`, `HasPrev`. [cursor.go:OffsetPagination] [cursor.go:NewOffsetPagination] [cursor.go:OffsetPagination.Validate] [cursor.go:OffsetPagination.TotalPages] [cursor.go:OffsetPagination.HasNext] [cursor.go:OffsetPagination.HasPrev]
- `PaginateOffset`: slices an in-memory result set into an `OffsetPaginatedResult[T]`. [cursor.go:PaginateOffset] [cursor.go:OffsetPaginatedResult]

## Invariants
- Fetch `Cursor.Limit()` rows: one more than the page size, to detect another page. [cursor.go:Cursor.Limit] [cursor.go:Paginate]
- Forward rows must be in ascending cursor order, backward rows in descending order. Pages are always returned ascending. [cursor.go:Paginate]
- `HasPrev` is always false going forward, and `HasNext` is always false going backward, because they are unknown. [cursor.go:paginateForward] [cursor.go:paginateBackward]
- `Validate` requires exactly one of `First` and `Last`, up to the given maximum. `CursorFromString` neither validates nor decodes: pass `After` and `Before` through `DecodeCursor` if they came from `EncodeCursor`. [cursor.go:Cursor.Validate] [cursor.go:CursorFromString]
- Cursors are not signed, so treat decoded values as user input. [cursor.go:DecodeCursor]
- `EncodeCursor` returns `""` if the value cannot be encoded. [cursor.go:EncodeCursor]

## Side Effects
- `PaginateOffset` sets `Total` on the `OffsetPagination` it is given, and its items share memory with the input slice. [cursor.go:PaginateOffset]

## Verification
- Run from the `http` directory: `go test ./pagination`
