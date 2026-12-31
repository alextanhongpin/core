# security/password

## Overview

Go module that hashes passwords with Argon2id and verifies them. It wraps `golang.org/x/crypto/argon2`. Each hash is a PHC string that records its own salt and cost. See [README.md](./README.md) for usage.

## Interface

- `New(Params)` returns a `Hasher`; `DefaultParams` is 64 MiB, 3 passes and 4 threads. [password.go:New] [password.go:Params] [password.go:DefaultParams] [password.go:Hasher]
- `Hasher.Hash` creates a hash, `Hasher.Verify` checks a password, and `Hasher.NeedsRehash` reports hashes made with another algorithm or cost. [password.go:Hasher.Hash] [password.go:Hasher.Verify] [password.go:Hasher.NeedsRehash]
- Errors: `ErrMismatch`, `ErrInvalidHash` and `ErrEmpty`. [password.go:ErrMismatch] [password.go:ErrInvalidHash] [password.go:ErrEmpty]

## Invariants

- Every hash has a new random 16-byte salt and a 32-byte key. [password.go:Hasher.Hash]
- An empty stored hash never matches, and costs the same as a real Argon2id check. [password.go:Hasher.Verify]
- `Verify` uses the cost in the stored hash, not the one in the `Hasher`, up to 1 GiB and 100 passes. [password.go:parse] [password.go:Params.validate]
- Only canonical `argon2id` version 19 strings and bcrypt hashes are accepted; new hashes are always Argon2id. [password.go:parse] [password.go:isBcrypt]
- Errors never contain the stored hash. [password.go:parse]

## Side Effects

- None, but each call uses `Params.Memory` until it returns. [password.go:Params]

## Verification

- Run: `go test ./...` from `security/password/`
