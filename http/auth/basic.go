package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
)

// BasicAuthConfig holds configuration for HTTP Basic Authentication middleware.
// Basic authentication uses username/password credentials encoded in the
// Authorization header as specified in RFC 7617.
type BasicAuthConfig struct {
	// Credentials maps usernames to hex-encoded SHA-256 password hashes, as
	// returned by HashPasswordSHA256. Plain-text passwords never match.
	Credentials map[string]string

	// Realm is the authentication realm displayed to users in browser dialogs.
	// This helps users understand what they're authenticating for.
	// If empty, defaults to "Restricted".
	Realm string
}

// BasicHandler creates an HTTP Basic Authentication middleware using the provided
// username/password-hash credentials, using the realm "User Visible Realm".
//
// The middleware performs constant-time password comparison to prevent timing attacks.
// Upon successful authentication, the username is stored in the request context
// and can be retrieved using auth.UsernameFromContext().
//
// Example:
//
//	credentials := map[string]string{
//	    "admin": auth.HashPasswordSHA256(os.Getenv("ADMIN_PASSWORD")),
//	    "user":  auth.HashPasswordSHA256(os.Getenv("USER_PASSWORD")),
//	}
//	handler := auth.BasicHandler(myHandler, credentials)
//	http.ListenAndServe(":8080", handler)
func BasicHandler(h http.Handler, credentials map[string]string) http.Handler {
	return BasicHandlerWithConfig(h, BasicAuthConfig{
		Credentials: credentials,
		Realm:       "User Visible Realm",
	})
}

// BasicHandlerWithConfig creates an HTTP Basic Authentication middleware with
// customizable configuration. This allows control over the authentication realm
// and credential storage.
//
// The middleware follows RFC 7617 and performs these steps:
//  1. Extracts credentials from the Authorization header
//  2. Validates credentials against the configured username/password map
//  3. Uses constant-time comparison to prevent timing attacks
//  4. Sets WWW-Authenticate header on authentication failures
//  5. Stores authenticated username in request context on success
//
// Example:
//
//	config := auth.BasicAuthConfig{
//	    Credentials: map[string]string{"admin": auth.HashPasswordSHA256(os.Getenv("ADMIN_PASSWORD"))},
//	    Realm:       "Admin Panel",
//	}
//	handler := auth.BasicHandlerWithConfig(myHandler, config)
func BasicHandlerWithConfig(h http.Handler, config BasicAuthConfig) http.Handler {
	// Use default realm if none provided
	realm := config.Realm
	if realm == "" {
		realm = "Restricted"
	}

	challenge := `Basic realm=` + quote(realm) + `, charset="UTF-8"`

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok {
			w.Header().Set("WWW-Authenticate", challenge)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Always compare against a hash, so the response time does not reveal
		// whether the username exists.
		hashedPassword, exists := config.Credentials[username]
		if !exists {
			hashedPassword = unknownUserHash
		}
		if !ComparePasswordHashSHA256(hashedPassword, password) || !exists {
			w.Header().Set("WWW-Authenticate", challenge)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		ctx := UsernameContext.WithValue(r.Context(), username)
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// unknownUserHash is compared against when the username is not configured.
// No password hashes to it, because it is not valid hex.
var unknownUserHash = strings.Repeat("x", sha256.Size*2)

// quote returns s as an RFC 9110 quoted-string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range []byte(s) {
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < ' ' || c == 0x7f:
			// Control characters are not allowed in header values.
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// HashPasswordSHA256 returns the hex-encoded SHA-256 hash of password, the
// format BasicHandler expects in its credentials map. SHA-256 is fast and
// unsalted, so use it for high-entropy secrets (API keys, generated
// passwords), not for user-chosen passwords.
func HashPasswordSHA256(password string) string {
	hash := sha256.Sum256([]byte(password))
	return hex.EncodeToString(hash[:])
}

// ComparePasswordHashSHA256 compares a SHA-256 hashed password with its possible plaintext equivalent.
func ComparePasswordHashSHA256(hashedPassword, password string) bool {
	return subtle.ConstantTimeCompare([]byte(hashedPassword), []byte(HashPasswordSHA256(password))) == 1
}
