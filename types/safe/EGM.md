# safe

## Overview
Cryptographic helpers: random secrets and keys, AES-GCM encryption, and HMAC-SHA256 signatures.

See the [README](./README.md) for examples.

## Interface
- `Secret`, `SecretString` and `SecretHex` generate random secrets of `n` bytes. [safe.go:Secret] [safe.go:SecretString] [safe.go:SecretHex]
- `GenerateKey(size)` creates an AES key. [aes_gcm.go:GenerateKey]
- `Encrypt` and `Decrypt` work on bytes; `EncryptString` and `DecryptString` use base64 text. [aes_gcm.go:Encrypt] [aes_gcm.go:Decrypt] [aes_gcm.go:EncryptString] [aes_gcm.go:DecryptString]
- `EncryptWithAAD` and `DecryptWithAAD` also authenticate extra data that is not encrypted. [aes_gcm.go:EncryptWithAAD] [aes_gcm.go:DecryptWithAAD]
- `Signature`, `SignatureString` and `SignatureHex` sign data. [safe.go:Signature] [safe.go:SignatureString] [safe.go:SignatureHex]
- `VerifySignature`, `VerifySignatureString` and `VerifySignatureHex` check signatures. [safe.go:VerifySignature] [safe.go:VerifySignatureString] [safe.go:VerifySignatureHex]
- `ErrInvalidKeySize`, `ErrInvalidCiphertext` and `ErrDecryptionFailed` are the sentinel errors. `DecryptString` returns `ErrInvalidCiphertext` for malformed base64. [aes_gcm.go:DecryptString] [aes_gcm.go:ErrInvalidKeySize] [aes_gcm.go:ErrInvalidCiphertext] [aes_gcm.go:ErrDecryptionFailed]

## Invariants
- AES keys must be 16, 24 or 32 bytes. [aes_gcm.go:newGCM] [aes_gcm.go:GenerateKey]
- Each encryption uses a new random nonce, stored at the front of the ciphertext; changing this layout breaks existing data. [aes_gcm.go:EncryptWithAAD] [aes_gcm.go:DecryptWithAAD]
- Decryption needs the same key and the same extra data; a mismatch returns `ErrDecryptionFailed`. [aes_gcm.go:DecryptWithAAD]
- Signatures are compared in constant time; do not compare them with `==`. [safe.go:VerifySignature]
- Verification always fails for an empty secret, which anyone could sign with. [safe.go:VerifySignature]
- Base64 text uses the URL-safe alphabet with padding. [safe.go:SecretString] [aes_gcm.go:EncryptString]

## Side Effects
- Reads random bytes from `crypto/rand`. [safe.go:Secret] [aes_gcm.go:GenerateKey] [aes_gcm.go:EncryptWithAAD]

## Verification
- Run from the `types` directory: `go test ./safe`
