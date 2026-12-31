// Package token creates random tokens for API keys, sessions, password resets
// and invitations.
//
// The client gets the token, and the server stores only its hash. Someone who
// reads the database therefore cannot use the tokens. Each kind of token has
// its own prefix, so a reset link cannot be used as an API key, and leaked keys
// are easy to search for.
package token

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrInvalid is returned for text that is not a token of the expected kind.
var ErrInvalid = errors.New("token: invalid token")

var (
	prefixPattern = regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`)
	secretPattern = regexp.MustCompile(`^[A-Z2-7]{26}$`)
)

// Kind is a kind of token, such as API keys. Create it with NewKind.
type Kind struct {
	prefix string
}

// NewKind returns the kind of token that starts with prefix, such as "acme_key"
// or "reset". A prefix has lowercase letters, digits and single underscores.
func NewKind(prefix string) (Kind, error) {
	if len(prefix) > 32 || !prefixPattern.MatchString(prefix) {
		return Kind{}, fmt.Errorf("token: invalid prefix %q", prefix)
	}

	return Kind{prefix: prefix}, nil
}

// MustKind is like NewKind but panics on error. Use it for package variables.
func MustKind(prefix string) Kind {
	k, err := NewKind(prefix)
	if err != nil {
		panic(err)
	}

	return k
}

// New returns a token with 130 random bits, and the hash to store. Give the
// token to the client; it cannot be recovered from the hash.
func (k Kind) New() (token, hash string) {
	if k.prefix == "" {
		panic("token: use NewKind to create a Kind")
	}
	token = k.prefix + "_" + rand.Text()

	return token, digest(token)
}

// Hash returns the stored hash of a token that a client sent, or ErrInvalid if
// it is not a token of this kind. Look the hash up in the database: the token
// is valid if it is there and has not expired.
func (k Kind) Hash(token string) (string, error) {
	secret, ok := strings.CutPrefix(token, k.prefix+"_")
	if k.prefix == "" || !ok || !secretPattern.MatchString(secret) {
		return "", ErrInvalid
	}

	return digest(token), nil
}

// digest uses a fast hash, which is enough because tokens cannot be guessed.
func digest(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}
