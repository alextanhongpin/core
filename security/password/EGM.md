# security/password

## Overview

Go module that hashes passwords with Argon2id and verifies them, limits those calls, and checks the strength of new passwords. It wraps `golang.org/x/crypto/argon2`. Each hash is a PHC string that records its own salt and cost. See [README.md](./README.md) for usage.

## Interface

- `Hasher` is the interface callers should depend on: `Hash`, `Verify` and `NeedsRehash`. [password.go:Hasher]
- `NewArgon2id(Params)` returns the implementation; `DefaultParams` is 64 MiB, 3 passes and 4 threads. [password.go:NewArgon2id] [password.go:Argon2id] [password.go:Params] [password.go:DefaultParams]
- `Throttle(next, Throttler)` limits calls at the same time, and `RateLimit(next, RateLimiter, key)` limits attempts per key. `core/sync/throttle` and `core/sync/ratelimit` fit these interfaces. [limit.go:Throttle] [limit.go:RateLimit] [limit.go:Throttler] [limit.go:RateLimiter]
- `Policy.Check` returns a `PolicyError` with every `Violation`. [policy.go:Policy.Check] [policy.go:PolicyError] [policy.go:Violation]
- `PwnedPasswords` is a `BreachChecker` for the Have I Been Pwned service. [pwned.go:PwnedPasswords] [policy.go:BreachChecker]
- Errors: `ErrMismatch`, `ErrInvalidHash`, `ErrEmpty`, `ErrRateLimited` and `ErrWeak`. [password.go:ErrMismatch] [password.go:ErrInvalidHash] [password.go:ErrEmpty] [limit.go:ErrRateLimited] [policy.go:ErrWeak]

## Invariants

- Every hash has a new random 16-byte salt and a 32-byte key. [password.go:Argon2id.Hash]
- An empty stored hash never matches, and costs the same as a real Argon2id check. [password.go:Argon2id.Verify]
- `Verify` uses the cost in the stored hash, not the one in the `Argon2id`, up to 1 GiB and 100 passes. [password.go:parse] [password.go:Params.validate]
- Only canonical `argon2id` version 19 strings and bcrypt hashes are accepted; new hashes are always Argon2id. [password.go:parse] [password.go:isBcrypt]
- Errors never contain the stored hash. [password.go:parse]
- A refused call never returns `ErrMismatch`, and a rate limit key that fails refuses the call. [limit.go:rateLimited.allow]
- A breach check that fails is not a `PolicyError`, and runs only if everything else passed. [policy.go:Policy.Check]

## Side Effects

- `PwnedPasswords` sends the first 5 characters of the password's SHA-1 hash over the network. Nothing else does network access. [pwned.go:PwnedPasswords.Breached]
- Each call uses `Params.Memory` until it returns. [password.go:Params]

## Verification

- Run: `go test ./...` from `security/password/`
