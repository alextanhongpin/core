# security/token

Random tokens for API keys, sessions, password resets and invitations. The server
stores only a hash, so someone who reads the database cannot use them.

```sh
go get github.com/alextanhongpin/core/security/token
```

Requires Go 1.26+. No third-party dependencies.

## Usage

```go
var (
	apiKeys = token.MustKind("acme_key")
	resets  = token.MustKind("reset")
)

// Issue: show key once, and store hash with the owner and expiry.
key, hash := apiKeys.New() // acme_key_K7QM2XVAPL4D6RTBHN3WYE5UCJ

// Check
hash, err := apiKeys.Hash(key)
if err != nil {
	return err // token.ErrInvalid: not one of our API keys
}
```

Then look the hash up:

```sql
SELECT user_id FROM api_keys WHERE hash = $1 AND expires_at > now();

-- A token that works once, such as a password reset
DELETE FROM resets WHERE hash = $1 AND expires_at > now() RETURNING user_id;
```

Each kind has its own prefix, so a reset token is refused as an API key. The
prefix also lets secret scanners find leaked keys. Start it with your own name: a
prefix such as `sk_live` belongs to Stripe and sets off false alarms.

## When to use something else

- **[http/auth](../../http/auth/) JWT:** when a service must check a token without
  a database. A JWT cannot be revoked before it expires; these tokens can.
- **[password](../password/):** for anything a person chooses. This package uses a
  fast hash, which is only safe for random tokens.

## Errors and pitfalls

- `Hash` checks only the form. A token is valid if its hash is in the database.
- Store an expiry. The package does not track one.
- After a password reset, delete the user's other reset tokens and sessions.
- Do not put session tokens in URLs, and never log tokens.
