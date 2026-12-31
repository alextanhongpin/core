# security/password

Hash and verify passwords with Argon2id (RFC 9106), limit how often that happens,
and check that new passwords are strong enough.

```sh
go get github.com/alextanhongpin/core/security/password
```

Requires Go 1.26.5+.

Passwords are hashed, not encrypted. Encryption can be reversed by anyone who
gets the key; a hash can only be checked. To encrypt data that you must read
back, use [crypto/pqc](../../crypto/pqc/).

## Usage

```go
hasher, err := password.NewArgon2id(password.DefaultParams())

// Sign up
if err := policy.Check(ctx, plain, username, email); err != nil {
	return err // see Requirements
}
stored, err := hasher.Hash(ctx, plain)

// Log in
if err := hasher.Verify(ctx, user.PasswordHash, plain); err != nil {
	// password.ErrMismatch: wrong password
	// password.ErrInvalidHash: the stored value is damaged
	// others: a limit was reached, or ctx was cancelled
	return err
}
if hasher.NeedsRehash(user.PasswordHash) {
	user.PasswordHash, err = hasher.Hash(ctx, plain) // and save it
}
```

When the account does not exist, still call `hasher.Verify(ctx, "", plain)`. It takes
as long as a real check and returns `ErrMismatch`, so timing does not reveal
which accounts exist.

Depend on the `Hasher` interface in your code, so that tests can use a fake and
the decorators below fit in.

## Limits

Two decorators solve two problems. Use both:

```go
var hasher password.Hasher = argon2id

// Protect the server: at most 8 hashes at once, so at most 8 x 64 MiB.
hasher = password.Throttle(hasher, throttle.MustNew(throttle.Config{
	Limit: 8, BacklogLimit: 64, BacklogTimeout: 2 * time.Second,
}))

// Protect the accounts: at most 10 attempts per key per minute.
hasher = password.RateLimit(hasher,
	ratelimit.MustNewFixedWindow(ratelimit.Config{Limit: 10, Period: time.Minute}),
	func(ctx context.Context) (string, error) { return attemptKey(ctx) })
```

Keep `RateLimit` outermost, so that refused attempts do not wait for a slot.

- The limiters come from [sync/throttle](../../sync/throttle/) and
  [sync/ratelimit](../../sync/ratelimit/). Anything with the same method works,
  such as a wrapper around [dsync/ratelimit](../../dsync/ratelimit/) to share the
  limit between replicas.
- `RateLimit` returns `ErrRateLimited`: reply 429. `Throttle` returns the
  throttler's error: reply 503. Never report either as a wrong password.
- `RateLimit` reads the key from the context. A key with only the account lets
  anyone lock its owner out, so combine the account with the client IP.
- `Hash` counts as an attempt too, including the one after `NeedsRehash`. If
  that one fails, let the login succeed and try again next time.

## Requirements

```go
policy := password.Policy{Breaches: password.PwnedPasswords{}}

err := policy.Check(ctx, plain, username, email, "MyService")

var weak *password.PolicyError
switch {
case errors.As(err, &weak):
	// weak.Violations: ["too_short", "contains_personal_info"]
case err != nil:
	// The breach service did not answer. Everything else passed.
}
```

| Check | Default |
| --- | --- |
| `MinLength` | 15 characters; use 8 if a second factor is required |
| `MaxLength` | 128 characters |
| Repeated characters and sequences | on |
| Username, email and other personal values | on, for the values you pass |
| `Breaches`: known from a data breach | off; set `PwnedPasswords{}` |
| `RequireLower`, `RequireUpper`, `RequireDigit`, `RequireSymbol` | off |

The defaults follow NIST SP 800-63B-4. It advises against character rules, since
they lead to passwords like `Password1!`, but you can turn them on if a standard
asks for them.

`PwnedPasswords` calls the free Have I Been Pwned service and sends only the
first 5 characters of the password's SHA-1 hash.

Check new passwords only. At login, old passwords must keep working after the
policy changes.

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
  default. Use `Throttle`.
- Limit the size of login requests. `Verify` hashes any length in full.
- The password is hashed byte for byte. If users may type accented characters,
  normalize to Unicode NFC first, since keyboards encode them differently.
