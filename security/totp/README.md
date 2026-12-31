# security/totp

Codes from an authenticator app (TOTP, RFC 6238) as a second factor, and recovery
codes for users who lose their device.

```sh
go get github.com/alextanhongpin/core/security/totp
```

Requires Go 1.26+. No third-party dependencies.

A user can be tricked into typing a code on a fake site. Offer
[passkeys](../passkey/) where you can, since they prevent that.

## Usage

```go
// 1. Set up. Show the URL as a QR code, and the text for typing it in.
secret := totp.NewSecret()
link, err := totp.URL(secret, "Example", "alice@example.com")
text := totp.EncodeSecret(secret)

// 2. Turn it on only after the user enters a first code, and save the step.
step, err := totp.Verify(secret, input, 0)

// 3. At each login, after the password.
step, err := totp.Verify(user.Secret, input, user.LastStep)
```

A code must work only once. Save `step` with a condition, and reject the login if
no row changed:

```sql
UPDATE users SET totp_last_step = $1 WHERE id = $2 AND totp_last_step < $1
```

## Recovery codes

```go
codes := totp.NewRecoveryCodes(10)
// Show every Code once. Store every Hash with the user ID.

hash := totp.HashRecoveryCode(input) // case, spaces and dashes do not matter
```

Delete the hash to use a code. If no row was deleted, the code is wrong:

```sql
DELETE FROM recovery_codes WHERE user_id = $1 AND hash = $2
```

## Errors and pitfalls

- **Rate-limit attempts per account.** There are only a million codes, and up to
  three are valid at any time.
- The server needs the secret, so it cannot be hashed. Encrypt it with
  `safe.EncryptWithAAD` from [types/safe](../../types/safe/), with the user ID as
  additional data.
- `URL` contains the secret. Do not log it or send it to a QR code service.
- `ErrInvalidSecret` means that the user has no usable secret. It is never a
  reason to skip the second factor.
- Codes are accepted for 30 seconds before and after their time, so the server
  clock must be right.
