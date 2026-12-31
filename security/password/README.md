# security/password

Hash and verify passwords with Argon2id (RFC 9106).

```sh
go get github.com/alextanhongpin/core/security/password
```

Requires Go 1.26+.

Passwords are hashed, not encrypted. Encryption can be reversed by anyone who
gets the key; a hash can only be checked. To encrypt data that you must read
back, use [crypto/pqc](../../crypto/pqc/).

## Usage

```go
hasher, err := password.New(password.DefaultParams())

// Sign up
stored, err := hasher.Hash(plain)

// Log in
if err := hasher.Verify(user.PasswordHash, plain); err != nil {
	// password.ErrMismatch: wrong password
	// password.ErrInvalidHash: the stored value is damaged
	return err
}
if hasher.NeedsRehash(user.PasswordHash) {
	user.PasswordHash, err = hasher.Hash(plain) // and save it
}
```

When the account does not exist, still call `hasher.Verify("", plain)`. It takes
as long as a real check and returns `ErrMismatch`, so timing does not reveal
which accounts exist.

## Cost

| | Memory | Time | Threads |
| --- | --- | --- | --- |
| `DefaultParams()` | 64 MiB | 3 | 4 |
| OWASP minimum | 19 MiB | 2 | 1 |

The default is the RFC 9106 recommendation for servers with limited memory. Run
`go test -bench .` on your hardware to see how long one hash takes.

Raise the cost at any time: old hashes still verify, and `NeedsRehash` reports
them so that you can replace them at the next login.

## Migrating from bcrypt

`Verify` accepts bcrypt hashes (`$2a$`, `$2b$`, `$2y$`) and `NeedsRehash` returns
true for them. The login code above therefore moves each user to Argon2id when
they next log in.

While both kinds exist, bcrypt and Argon2id checks take different times, which
can reveal which kind an account has.

## Errors and pitfalls

- Every call uses `Params.Memory`, so 100 logins at once need 6.4 GiB with the
  default. Limit them with [sync/throttle](../../sync/throttle/) and rate-limit
  login attempts.
- Limit the size of the password in the request. Any length is hashed in full.
- The password is hashed byte for byte. If users may type accented characters,
  normalize to Unicode NFC first, since keyboards encode them differently.
- Length rules and checks against leaked passwords are up to the application.
