# assert

## Overview
Builds validation messages for fields. A check returns an empty string when it passes and a message when it fails. Uses [email](../email/EGM.md) for address checks.

See the [README](./README.md) for examples.

## Interface
- `Is(ok, msg, args...)` returns the formatted message when `ok` is false. [assert.go:Is]
- `Required(v, assertions...)` and `Optional(v, assertions...)` join the messages for one field. [assert.go:Required] [assert.go:Optional]
- `Map(kv)` returns a new map with only the failed fields. [assert.go:Map]
- `IsZero(v)` reports nil, zero values, empty maps and slices, and pointers to zero values. [assert.go:IsZero]
- `MinLength`, `MaxLength`, `Range`, `Email` and `OneOf` are ready-made checks. [assert.go:MinLength] [assert.go:MaxLength] [assert.go:Range] [assert.go:Email] [assert.go:OneOf]

## Invariants
- An empty string means valid; new checks must keep this convention because `Required` and `Map` skip empty messages. [assert.go:Required] [assert.go:Map]
- `Optional` ignores all assertions when the value is zero. [assert.go:Optional]
- Lengths count runes, not bytes. [assert.go:MinLength] [assert.go:MaxLength]
- `Range` includes both bounds. [assert.go:Range]
- `Is` always formats `msg` with `fmt.Sprintf`, so a literal percent sign must be written `%%`. [assert.go:Is]

## Side Effects
- None

## Verification
- Run from the `types` directory: `go test ./assert`
