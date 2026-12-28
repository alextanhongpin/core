# crypto/pqc

Quantum-safe public-key encryption behind a small, algorithm-agile API.

```sh
go get github.com/alextanhongpin/core/crypto/pqc
```

Requires Go 1.26+ (it builds on the standard library's `crypto/hpke`). No
third-party dependencies.

## Why

Data encrypted today with classical public-key crypto (RSA, ECDH) can be
recorded now and decrypted once large quantum computers exist
("harvest now, decrypt later"). This package seals data with HPKE (RFC 9180)
using the **hybrid ML-KEM-768 + X25519** KEM by default: it stays secure as long
as either the post-quantum or the classical component holds.

## Usage

```go
key, err := pqc.GenerateKey("2026-12", pqc.HybridMLKEM768X25519)
if err != nil {
	return err
}

// Share the public key with senders.
pubBytes, _ := key.Public().MarshalBinary()
pub, _ := pqc.ParsePublicKey(pubBytes)

aad := []byte("users/42/ssn") // authenticated context, not encrypted
envelope, err := pub.Encrypt([]byte("123-45-6789"), aad)

plaintext, err := key.Decrypt(envelope, aad)
```

Code that only needs to encrypt or decrypt should depend on the `Encrypter` and
`Decrypter` interfaces. `*PrivateKey` and `*Keyring` implement both; `*PublicKey`
only encrypts.

## Suites

| Suite | KEM | Quantum safe | Use |
| --- | --- | --- | --- |
| `HybridMLKEM768X25519` | ML-KEM-768 + X25519 | yes | Default. |
| `MLKEM1024` | ML-KEM-1024 | yes | Policies that require ML-KEM-1024 (for example CNSA 2.0). |
| `ClassicalX25519` | DHKEM(X25519) | **no** | Decrypting data from before a migration. |

`MLKEM1024` derives keys with HKDF-SHA384 and the others with HKDF-SHA256. All
encrypt with AES-256-GCM. `Suite.String` gives the HPKE identifiers.

## Key rotation and migration

Every envelope records its suite and key ID. A `Keyring` encrypts with its
primary key and decrypts with any key it holds, so you can switch keys or
algorithms and re-encrypt stored data lazily:

```go
ring, err := pqc.NewKeyring(newHybridKey, oldClassicalKey)

plaintext, err := ring.Decrypt(stored, aad)
if rotate, _ := ring.NeedsRotation(stored); rotate {
	stored, err = ring.Encrypt(plaintext, aad)
}
```

## Envelope format

```
"PQE" v1 | kem u16 | kdf u16 | aead u16 | idLen u8 | keyID | encLen u16 | enc | ciphertext
```

The header up to the key ID is passed as the HPKE `info` parameter, so changing
the suite or key ID makes decryption fail. A key also refuses envelopes whose
suite differs from its own, which blocks downgrade to a weaker algorithm.

## Errors and pitfalls

- Decryption failures return `ErrDecrypt` with no detail; use `errors.Is`.
  `ErrMalformed`, `ErrUnknownKey` and `ErrSuiteMismatch` describe the envelope,
  not the secret.
- Key IDs are stored in clear text in every envelope. Do not put secrets in them.
- `PrivateKey.MarshalBinary` returns secret material; store it in a KMS or
  secret manager.
- The same `aad` must be passed to `Encrypt` and `Decrypt`.
- This is public-key encryption. To share one symmetric key between services,
  or for large files, use it to wrap a data key (envelope encryption) rather
  than encrypting gigabytes directly.
