# security/token

## Overview

Go module that creates random tokens and the hashes to store for them, with only the standard library. See [README.md](./README.md) for usage.

## Interface

- `NewKind(prefix)` and `MustKind(prefix)` define a `Kind` of token. [token.go:NewKind] [token.go:MustKind] [token.go:Kind]
- `Kind.New` returns a token and its hash; `Kind.Hash` checks the form of a token and returns its hash. [token.go:Kind.New] [token.go:Kind.Hash]
- Error: `ErrInvalid`. [token.go:ErrInvalid]

## Invariants

- A token is `<prefix>_` and 26 base32 characters, with 130 random bits. [token.go:Kind.New]
- A `Kind` refuses tokens with another prefix. [token.go:Kind.Hash]
- The hash is SHA-256 in hex of the whole token, including the prefix. Changing this breaks stored hashes. [token.go:digest]
- Expiry, single use and revocation are up to the caller. [token.go:Kind.Hash]

## Side Effects

- None.

## Verification

- Run: `go test ./...` from `security/token/`
