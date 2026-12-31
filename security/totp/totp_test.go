package totp_test

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/security/totp"
)

var secret = []byte("12345678901234567890")

// The vectors are from RFC 6238, appendix B, cut to 6 digits.
func TestRFC6238(t *testing.T) {
	for unix, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got, err := totp.Code(secret, time.Unix(unix, 0)); err != nil || got != want {
			t.Errorf("at %d: got %s, %v, want %s", unix, got, err, want)
		}
	}
}

func TestVerify(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		at := func(d time.Duration) string {
			c, err := totp.Code(secret, now.Add(d))
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		for d, ok := range map[time.Duration]bool{
			0: true, -30 * time.Second: true, 30 * time.Second: true,
			-60 * time.Second: false, 60 * time.Second: false,
		} {
			step, err := totp.Verify(secret, at(d), 0)
			if ok != (err == nil) {
				t.Errorf("code of %v: error %v", d, err)
			}
			if ok && step != now.Add(d).Unix()/30 {
				t.Errorf("code of %v: step %d", d, step)
			}
		}

		c := at(0)
		step, err := totp.Verify(secret, c[:3]+" "+c[3:], 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := totp.Verify(secret, c, step); !errors.Is(err, totp.ErrInvalidCode) {
			t.Errorf("a code worked twice: %v", err)
		}
		if _, err := totp.Verify(secret, at(-30*time.Second), step); !errors.Is(err, totp.ErrInvalidCode) {
			t.Errorf("an older code worked: %v", err)
		}
		if _, err := totp.Verify(secret, at(30*time.Second), step); err != nil {
			t.Errorf("a newer code failed: %v", err)
		}
		for _, input := range []string{"", c[:5], c + "0", "abcdef"} {
			if _, err := totp.Verify(secret, input, 0); !errors.Is(err, totp.ErrInvalidCode) {
				t.Errorf("input %q: %v", input, err)
			}
		}
	})
}

func TestMissingSecret(t *testing.T) {
	if _, err := totp.Verify(nil, "328482", 0); !errors.Is(err, totp.ErrInvalidSecret) {
		t.Errorf("Verify: %v", err)
	}
	if _, err := totp.Code(nil, time.Now()); !errors.Is(err, totp.ErrInvalidSecret) {
		t.Errorf("Code: %v", err)
	}
	if _, err := totp.URL(nil, "a", "b"); !errors.Is(err, totp.ErrInvalidSecret) {
		t.Errorf("URL: %v", err)
	}
}

func TestURL(t *testing.T) {
	s, err := totp.URL(secret, "Rock & Roll=1", "alice+1@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s, "?") && strings.Contains(s, " ") {
		t.Errorf("url has spaces: %s", s)
	}
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/Rock & Roll=1:alice+1@example.com" ||
		q.Get("issuer") != "Rock & Roll=1" || q.Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" ||
		q.Get("digits") != "6" || q.Get("period") != "30" || q.Get("algorithm") != "SHA1" {
		t.Errorf("url = %s", s)
	}
	for _, names := range [][2]string{{"", "a"}, {"a", ""}, {"a:b", "c"}, {"a", "b:c"}} {
		if _, err := totp.URL(secret, names[0], names[1]); err == nil {
			t.Errorf("%q was accepted", names)
		}
	}
}

func TestNewSecret(t *testing.T) {
	a, b := totp.NewSecret(), totp.NewSecret()
	if len(a) != 20 || string(a) == string(b) {
		t.Fatalf("secrets %x and %x", a, b)
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes := totp.NewRecoveryCodes(10)
	seen := map[string]bool{}
	for _, c := range codes {
		if !regexp.MustCompile(`^([A-Z2-7]{4}-){3}[A-Z2-7]{4}$`).MatchString(c.Code) {
			t.Errorf("code = %s", c.Code)
		}
		typed := " " + strings.ToLower(strings.ReplaceAll(c.Code, "-", " "))
		if totp.HashRecoveryCode(typed) != c.Hash {
			t.Errorf("%q does not match", typed)
		}
		seen[c.Hash] = true
	}
	if len(seen) != 10 {
		t.Errorf("%d different codes", len(seen))
	}
}
