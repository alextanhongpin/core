# crypto/pqc

## Overview

Go module for public-key encryption that stays safe against quantum computers. It wraps the standard library's `crypto/hpke`. Each envelope records its suite and key ID, so keys and algorithms can be changed over time. See [README.md](./README.md) for usage and the envelope format.

## Interface

- `Encrypter` and `Decrypter` are the interfaces callers should depend on. [pqc.go:Encrypter] [pqc.go:Decrypter]
- Suites: `HybridMLKEM768X25519` (recommended), `MLKEM1024`, and `ClassicalX25519`, which is not quantum safe. `String` gives a suite's HPKE identifiers. [pqc.go:Suite.String] [pqc.go:HybridMLKEM768X25519] [pqc.go:MLKEM1024] [pqc.go:ClassicalX25519]
- `GenerateKey(id, suite)` creates a `PrivateKey`, which encrypts, decrypts and gives its `Public` half. [pqc.go:GenerateKey] [pqc.go:PrivateKey.Encrypt] [pqc.go:PrivateKey.Decrypt] [pqc.go:PrivateKey.Public]
- `PublicKey` only encrypts. [pqc.go:PublicKey.Encrypt]
- Keys are saved with `MarshalBinary` and read with `ParsePublicKey` or `ParsePrivateKey`. [pqc.go:PublicKey.MarshalBinary] [pqc.go:PrivateKey.MarshalBinary] [pqc.go:ParsePublicKey] [pqc.go:ParsePrivateKey]
- `NewKeyring(primary, old...)` encrypts with the primary key and decrypts with any key it holds. `NeedsRotation` reports envelopes sealed to another key, and `Primary` returns the primary key. [pqc.go:Keyring.Primary] [pqc.go:NewKeyring] [pqc.go:Keyring.Encrypt] [pqc.go:Keyring.Decrypt] [pqc.go:Keyring.NeedsRotation]
- Errors: `ErrDecrypt`, `ErrMalformed`, `ErrUnknownKey`, `ErrSuiteMismatch` and `ErrInvalidKeyID`. [pqc.go:ErrDecrypt] [pqc.go:ErrMalformed] [pqc.go:ErrUnknownKey] [pqc.go:ErrSuiteMismatch] [pqc.go:ErrInvalidKeyID]

## Invariants

- Key IDs are 1 to 255 bytes and are stored in clear text in every envelope. [pqc.go:GenerateKey] [pqc.go:appendSuiteID]
- The same `aad` must be given to encrypt and decrypt. [pqc.go:Encrypter]
- The envelope header is bound into the encryption, so changing the suite or key ID makes decryption fail. [pqc.go:PublicKey.Encrypt] [pqc.go:PrivateKey.open]
- A key refuses an envelope whose suite differs from its own, which blocks downgrades. [pqc.go:PrivateKey.open]
- Failed decryption returns `ErrDecrypt` with no detail. [pqc.go:PrivateKey.open]
- Key IDs in a keyring are unique, and a keyring does not change after construction. [pqc.go:NewKeyring] [pqc.go:Keyring]
- The wire format is version 1, with magic `PQE` for envelopes and `PQK` for keys; other versions are rejected. [pqc.go:version] [pqc.go:envelopeMagic] [pqc.go:keyMagic] [pqc.go:parseEnvelope] [pqc.go:parseKey]

## Side Effects

- None. The package does no file or network access and changes no shared state, but the output of `PrivateKey.MarshalBinary` is secret and must be stored safely. [pqc.go:PrivateKey.MarshalBinary]

## Verification

- Run: `go test ./...` from `crypto/pqc/`
