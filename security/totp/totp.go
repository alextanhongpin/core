// Package totp adds authenticator app codes (TOTP, RFC 6238) as a second
// factor, with recovery codes for users who lose their device.
//
// It uses SHA-1, 6 digits and 30 seconds, because many authenticator apps
// ignore other settings. SHA-1 is safe in this use.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	period     = 30
	digits     = 6
	secretSize = 20
	// minSecretSize allows secrets that other systems created. It mainly
	// rejects a missing secret, whose codes anyone could compute.
	minSecretSize = 10
	// skew is how many steps a clock may be off in each direction.
	skew = 1
)

var (
	// ErrInvalidCode is returned for a code that is wrong, expired or already
	// used.
	ErrInvalidCode = errors.New("totp: invalid code")
	// ErrInvalidSecret is returned for a secret that is missing or too short.
	ErrInvalidSecret = errors.New("totp: invalid secret")
)

var base32Encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a random secret for one user. The server needs it to check
// codes, so it cannot be hashed: encrypt it before you store it.
func NewSecret() []byte {
	b := make([]byte, secretSize)
	_, _ = rand.Read(b) // never fails

	return b
}

// EncodeSecret returns the base32 text that a user can type into an app when
// they cannot scan a QR code.
func EncodeSecret(secret []byte) string {
	return base32Encoding.EncodeToString(secret)
}

// URL returns the otpauth URL to show as a QR code. It contains the secret, so
// create the QR code yourself and do not log the URL. issuer is the name of the
// service and account the name of the user; neither may contain a colon.
func URL(secret []byte, issuer, account string) (string, error) {
	if len(secret) < minSecretSize {
		return "", ErrInvalidSecret
	}
	if issuer == "" || account == "" || strings.Contains(issuer+account, ":") {
		return "", errors.New("totp: issuer and account must be set and have no colon")
	}

	// Apps show a "+" literally, so spaces are encoded as %20.
	issuer = url.PathEscape(issuer)
	query := "secret=" + EncodeSecret(secret) + "&issuer=" + strings.ReplaceAll(issuer, "&", "%26") +
		fmt.Sprintf("&algorithm=SHA1&digits=%d&period=%d", digits, period)

	return "otpauth://totp/" + issuer + ":" + url.PathEscape(account) + "?" + query, nil
}

// Code returns the code for a moment in time, for tests and command-line tools.
func Code(secret []byte, t time.Time) (string, error) {
	if len(secret) < minSecretSize {
		return "", ErrInvalidSecret
	}

	return code(secret, t.Unix()/period), nil
}

// Verify checks a code and returns the time step it belongs to. Codes from one
// step (30 seconds) before or after now are accepted too.
//
// A code must work only once. Store the returned step with the user, and pass
// it as lastStep next time; use 0 the first time. Codes up to lastStep are
// rejected. To also stop two requests at the same moment, save the step only if
// it is greater than the stored one, and reject the login if it is not.
func Verify(secret []byte, input string, lastStep int64) (int64, error) {
	if len(secret) < minSecretSize {
		return 0, ErrInvalidSecret
	}

	// Apps show "123 456", so users type and paste spaces.
	input = strings.ReplaceAll(input, " ", "")
	now := time.Now().Unix() / period
	var matched int64
	for step := now - skew; step <= now+skew; step++ {
		if subtle.ConstantTimeCompare([]byte(code(secret, step)), []byte(input)) == 1 && step > lastStep {
			matched = step
		}
	}
	if matched == 0 {
		return 0, ErrInvalidCode
	}

	return matched, nil
}

// code implements HOTP (RFC 4226).
func code(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0xf
	value := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff

	return fmt.Sprintf("%0*d", digits, value%1_000_000)
}

// RecoveryCode is a code that replaces a TOTP code once.
type RecoveryCode struct {
	// Code is shown to the user once, and never stored.
	Code string
	// Hash is stored. Delete it when the code is used.
	Hash string
}

// NewRecoveryCodes returns n codes such as "K7QM-2XVA-PL4D-6RTB" with 80 random
// bits each.
func NewRecoveryCodes(n int) []RecoveryCode {
	codes := make([]RecoveryCode, n)
	for i := range codes {
		s := rand.Text()
		c := s[:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:16]
		codes[i] = RecoveryCode{Code: c, Hash: HashRecoveryCode(c)}
	}

	return codes
}

// HashRecoveryCode returns the hash to look up for a code that a user typed.
// Case, spaces and dashes do not matter. The codes are random, so a fast hash
// is enough.
func HashRecoveryCode(input string) string {
	input = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(input))
	sum := sha256.Sum256([]byte(input))

	return hex.EncodeToString(sum[:])
}
