# security/totp

## Overview

Go module for authenticator app codes (TOTP, RFC 6238) and recovery codes, with only the standard library. See [README.md](./README.md) for usage.

## Interface

- `NewSecret`, `EncodeSecret` and `URL` set up an app. [totp.go:NewSecret] [totp.go:EncodeSecret] [totp.go:URL]
- `Verify(secret, input, lastStep)` checks a code and returns its time step. `Code` returns the code for a moment in time. [totp.go:Verify] [totp.go:Code]
- `NewRecoveryCodes(n)` creates codes with their hashes; `HashRecoveryCode` hashes what a user typed. [totp.go:NewRecoveryCodes] [totp.go:HashRecoveryCode] [totp.go:RecoveryCode]
- Errors: `ErrInvalidCode` and `ErrInvalidSecret`. [totp.go:ErrInvalidCode] [totp.go:ErrInvalidSecret]

## Invariants

- Always SHA-1, 6 digits and 30 seconds, which every app supports. [totp.go:URL]
- Codes from one step before or after now are accepted, but none up to `lastStep`. The caller must store the step. [totp.go:Verify]
- Secrets under 10 bytes are refused, so a missing secret never verifies. [totp.go:Verify]
- Recovery codes have 80 random bits. [totp.go:NewRecoveryCodes]

## Side Effects

- None.

## Verification

- Run: `go test ./...` from `security/totp/`
