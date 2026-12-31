package password

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultMinLength is the minimum that NIST SP 800-63B-4 sets for a
	// password that is the only factor. With a second factor it is 8.
	DefaultMinLength = 15
	// DefaultMaxLength leaves room for long passphrases.
	DefaultMaxLength = 128

	// minPersonal is the shortest personal value that is searched for. Shorter
	// ones appear in good passwords by chance.
	minPersonal = 4
)

// ErrWeak matches every *PolicyError with errors.Is.
var ErrWeak = errors.New("password: does not meet the requirements")

// Violation is a requirement that a password does not meet. The values are
// stable, so a client can translate them.
type Violation string

// Violations.
const (
	TooShort      Violation = "too_short"
	TooLong       Violation = "too_long"
	TooSimple     Violation = "too_simple" // such as "aaaaaaaaaaaaaaa" or "abcdefghijklmno"
	HasPersonal   Violation = "contains_personal_info"
	MissingLower  Violation = "missing_lowercase"
	MissingUpper  Violation = "missing_uppercase"
	MissingDigit  Violation = "missing_digit"
	MissingSymbol Violation = "missing_symbol"
	Breached      Violation = "breached"
)

// PolicyError lists every requirement that a password does not meet.
type PolicyError struct {
	Violations []Violation
}

func (e *PolicyError) Error() string {
	names := make([]string, len(e.Violations))
	for i, v := range e.Violations {
		names[i] = string(v)
	}

	return ErrWeak.Error() + ": " + strings.Join(names, ", ")
}

// Is makes errors.Is(err, ErrWeak) true.
func (e *PolicyError) Is(target error) bool { return target == ErrWeak }

// BreachChecker reports whether a password is known from a data breach.
type BreachChecker interface {
	Breached(ctx context.Context, password string) (bool, error)
}

// Policy is the set of requirements for a new password. The zero value checks
// the default length, simple patterns and personal information.
type Policy struct {
	// MinLength and MaxLength count characters, not bytes. Zero means
	// DefaultMinLength and DefaultMaxLength.
	MinLength, MaxLength int
	// The character rules are off by default. NIST advises against them,
	// because they lead to predictable passwords such as "Password1!". Turn
	// them on only if a standard you must follow asks for them. Everything
	// that is not a letter or digit is a symbol, including a space.
	RequireLower, RequireUpper, RequireDigit, RequireSymbol bool
	// Breaches rejects passwords that attackers already know, which is the
	// most useful check of all. See PwnedPasswords.
	Breaches BreachChecker
}

// Check returns a *PolicyError if password does not meet the policy. personal
// lists values that it must not contain, such as the username, email address
// and name of the service; case and values under 4 characters are ignored.
//
// Any other error means that the breach check failed, and that password passed
// everything else. The caller decides whether to accept it.
//
// Use Check when a password is chosen, not at login: existing passwords must
// keep working when the policy changes.
func (p Policy) Check(ctx context.Context, password string, personal ...string) error {
	minLength, maxLength := p.MinLength, p.MaxLength
	if minLength == 0 {
		minLength = DefaultMinLength
	}
	if maxLength == 0 {
		maxLength = DefaultMaxLength
	}

	// Nothing else looks at a password that is too long, so its size cannot be
	// used to keep the server busy.
	length := utf8.RuneCountInString(password)
	if length > maxLength {
		return &PolicyError{Violations: []Violation{TooLong}}
	}

	var lower, upper, digit, symbol bool
	for _, r := range password {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		case !unicode.IsLetter(r):
			symbol = true
		}
	}

	var found []Violation
	for _, rule := range []struct {
		broken    bool
		violation Violation
	}{
		{length < minLength, TooShort},
		{isSimple(password), TooSimple},
		{containsPersonal(password, personal), HasPersonal},
		{p.RequireLower && !lower, MissingLower},
		{p.RequireUpper && !upper, MissingUpper},
		{p.RequireDigit && !digit, MissingDigit},
		{p.RequireSymbol && !symbol, MissingSymbol},
	} {
		if rule.broken {
			found = append(found, rule.violation)
		}
	}
	if len(found) > 0 {
		return &PolicyError{Violations: found}
	}

	if p.Breaches != nil {
		breached, err := p.Breaches.Breached(ctx, password)
		if err != nil {
			return fmt.Errorf("password: breach check: %w", err)
		}
		if breached {
			return &PolicyError{Violations: []Violation{Breached}}
		}
	}

	return nil
}

// isSimple reports passwords with fewer than 5 different characters, and
// sequences such as "abcdef" and "987654".
func isSimple(password string) bool {
	runes := []rune(password)
	if len(runes) == 0 {
		return false // too short, which says enough
	}

	distinct := make(map[rune]struct{})
	up, down := true, true
	for i, r := range runes {
		distinct[r] = struct{}{}
		if i > 0 {
			up = up && r == runes[i-1]+1
			down = down && r == runes[i-1]-1
		}
	}

	return len(distinct) < 5 || up || down
}

func containsPersonal(password string, personal []string) bool {
	password = strings.ToLower(password)
	for _, value := range personal {
		value = strings.ToLower(strings.TrimSpace(value))
		// For an email address, the part before the @ is enough.
		if name, _, ok := strings.Cut(value, "@"); ok {
			value = name
		}
		if utf8.RuneCountInString(value) >= minPersonal && strings.Contains(password, value) {
			return true
		}
	}

	return false
}
