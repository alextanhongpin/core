// Package password hashes and verifies passwords with Argon2id (RFC 9106).
//
// Hashes are one-way: a password can be checked but never recovered. Each hash
// is a PHC string that records its own salt and cost, so the cost can be raised
// later without breaking stored hashes. Bcrypt hashes can be verified too, to
// move an existing user table to Argon2id one login at a time.
package password

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

const (
	saltSize = 16
	keySize  = 32

	// Limits on the cost, so that a corrupt or planted hash cannot make Verify
	// use all memory.
	maxMemory = 1 << 20 // 1 GiB
	maxTime   = 100
)

var (
	// ErrMismatch is returned when the password is wrong.
	ErrMismatch = errors.New("password: mismatch")
	// ErrInvalidHash is returned when a stored hash cannot be read. It points
	// to a problem with the data, not with the password.
	ErrInvalidHash = errors.New("password: invalid hash")
	// ErrEmpty is returned when an empty password is hashed.
	ErrEmpty = errors.New("password: empty password")
)

// Params is the cost of a hash. Higher values slow down attackers and logins
// alike.
type Params struct {
	// Memory in KiB. Every Hash or Verify in progress uses this much.
	Memory uint32
	// Time is the number of passes over the memory.
	Time uint32
	// Threads is the number of lanes computed in parallel.
	Threads uint8
}

// DefaultParams returns the RFC 9106 recommendation for servers that cannot
// spend 2 GiB per hash: 64 MiB, 3 passes, 4 threads.
func DefaultParams() Params {
	return Params{Memory: 64 << 10, Time: 3, Threads: 4}
}

func (p Params) validate() error {
	switch {
	case p.Threads < 1:
		return errors.New("threads must be at least 1")
	case p.Time < 1 || p.Time > maxTime:
		return fmt.Errorf("time must be 1 to %d", maxTime)
	case p.Memory < 8*uint32(p.Threads) || p.Memory > maxMemory:
		return fmt.Errorf("memory must be 8 KiB per thread to %d KiB", maxMemory)
	}

	return nil
}

// Hasher hashes and verifies passwords. Depend on it instead of *Argon2id, so
// that decorators such as Throttle and RateLimit can be added.
type Hasher interface {
	// Hash returns a new hash of password for storage.
	Hash(ctx context.Context, password string) (string, error)
	// Verify returns nil if password matches the stored hash, and ErrMismatch
	// if it does not. Any other error means that the password was not checked.
	Verify(ctx context.Context, stored, password string) error
	// NeedsRehash reports whether stored should be replaced by a new Hash
	// after a successful Verify.
	NeedsRehash(stored string) bool
}

var _ Hasher = (*Argon2id)(nil)

// Argon2id is the Hasher that does the work. It is safe for concurrent use. A
// hash that has begun does not stop when its context is cancelled.
type Argon2id struct {
	params Params
	dummy  hash
}

// NewArgon2id returns a Hasher that creates hashes with the given cost.
func NewArgon2id(params Params) (*Argon2id, error) {
	if err := params.validate(); err != nil {
		return nil, fmt.Errorf("password: %w", err)
	}

	// The key is random, so no known password matches it.
	return &Argon2id{params: params, dummy: hash{
		params: params,
		salt:   randomBytes(saltSize),
		key:    randomBytes(keySize),
	}}, nil
}

// Hash returns a new hash of password with a random salt, for storage.
func (h *Argon2id) Hash(ctx context.Context, password string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if password == "" {
		return "", ErrEmpty
	}

	v := hash{params: h.params, salt: randomBytes(saltSize)}
	v.key = v.derive(password, keySize)

	return v.String(), nil
}

// Verify returns nil if password matches the stored hash, and ErrMismatch if
// it does not.
//
// If the account does not exist or has no password, pass an empty stored hash.
// Verify then does the same work and returns ErrMismatch, so the response time
// does not reveal which accounts exist.
func (h *Argon2id) Verify(ctx context.Context, stored, password string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if stored == "" {
		h.dummy.matches(password)
		return ErrMismatch
	}

	if isBcrypt(stored) {
		err := bcrypt.CompareHashAndPassword([]byte(stored), []byte(password))
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return ErrMismatch
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidHash, err)
		}

		return nil
	}

	v, err := parse(stored)
	if err != nil {
		return err
	}
	if !v.matches(password) {
		return ErrMismatch
	}

	return nil
}

// NeedsRehash reports whether stored was not made with the current algorithm
// and cost. Call it after a successful Verify, while the password is at hand,
// and store a new Hash if it returns true.
func (h *Argon2id) NeedsRehash(stored string) bool {
	v, err := parse(stored)

	return err != nil || v.params != h.params || len(v.salt) != saltSize || len(v.key) != keySize
}

type hash struct {
	params    Params
	salt, key []byte
}

func (v hash) derive(password string, size int) []byte {
	return argon2.IDKey([]byte(password), v.salt, v.params.Time, v.params.Memory, v.params.Threads, uint32(size))
}

func (v hash) matches(password string) bool {
	return subtle.ConstantTimeCompare(v.derive(password, len(v.key)), v.key) == 1
}

var encoding = base64.RawStdEncoding.Strict()

// String returns the PHC string that other Argon2 libraries read and write.
func (v hash) String() string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, v.params.Memory, v.params.Time, v.params.Threads,
		encoding.EncodeToString(v.salt), encoding.EncodeToString(v.key))
}

func parse(s string) (hash, error) {
	// Errors never include the hash, because they end up in logs.
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return hash{}, fmt.Errorf("%w: not an argon2id hash", ErrInvalidHash)
	}
	if parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return hash{}, fmt.Errorf("%w: unsupported version", ErrInvalidHash)
	}

	var v hash
	p := &v.params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return hash{}, fmt.Errorf("%w: malformed parameters", ErrInvalidHash)
	}
	if err := p.validate(); err != nil {
		return hash{}, fmt.Errorf("%w: %w", ErrInvalidHash, err)
	}

	var saltErr, keyErr error
	v.salt, saltErr = encoding.DecodeString(parts[4])
	v.key, keyErr = encoding.DecodeString(parts[5])
	// A short key would match many passwords.
	if saltErr != nil || keyErr != nil || len(v.salt) < 8 || len(v.key) < 16 || len(v.key) > 64 {
		return hash{}, fmt.Errorf("%w: malformed salt or key", ErrInvalidHash)
	}
	// This rejects any other spelling of the same values, such as trailing text.
	if v.String() != s {
		return hash{}, fmt.Errorf("%w: not in canonical form", ErrInvalidHash)
	}

	return v, nil
}

func isBcrypt(s string) bool {
	return strings.HasPrefix(s, "$2a$") || strings.HasPrefix(s, "$2b$") || strings.HasPrefix(s, "$2y$")
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails

	return b
}
