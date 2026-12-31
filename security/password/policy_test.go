package password_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/security/password"
)

func TestPolicy(t *testing.T) {
	strict := password.Policy{MinLength: 8, RequireLower: true, RequireUpper: true, RequireDigit: true, RequireSymbol: true}
	tests := map[string]struct {
		policy   password.Policy
		password string
		want     []password.Violation
	}{
		"passphrase":        {password.Policy{}, "correct horse battery", nil},
		"empty":             {password.Policy{}, "", []password.Violation{password.TooShort}},
		"14 characters":     {password.Policy{}, "k3vq9xw2mzp7rt", []password.Violation{password.TooShort}},
		"15 characters":     {password.Policy{}, "k3vq9xw2mzp7rtb", nil},
		"characters":        {password.Policy{MinLength: 8}, "пароль", []password.Violation{password.TooShort}},
		"128 characters":    {password.Policy{}, strings.Repeat("abcdeg", 22)[:128], nil},
		"129 characters":    {password.Policy{}, strings.Repeat("abcdeg", 22)[:129], []password.Violation{password.TooLong}},
		"repeated":          {password.Policy{}, "aaaaaaaaaaaaaaaaaa", []password.Violation{password.TooSimple}},
		"few characters":    {password.Policy{}, "abcdabcdabcdabcd", []password.Violation{password.TooSimple}},
		"sequence":          {password.Policy{}, "abcdefghijklmnop", []password.Violation{password.TooSimple}},
		"sequence down":     {password.Policy{MinLength: 8}, "987654321", []password.Violation{password.TooSimple}},
		"username":          {password.Policy{}, "xx-ALICE-has-a-cat", []password.Violation{password.HasPersonal}},
		"email":             {password.Policy{}, "wonder.land is fun!", []password.Violation{password.HasPersonal}},
		"short name is ok":  {password.Policy{}, "bob likes blue cheese", nil},
		"strict ok":         {strict, "Tr0ub4dor&3", nil},
		"strict lower only": {strict, "troubador", []password.Violation{password.MissingUpper, password.MissingDigit, password.MissingSymbol}},
		"strict upper only": {strict, "TROUBADOR", []password.Violation{password.MissingLower, password.MissingDigit, password.MissingSymbol}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := tc.policy.Check(t.Context(), tc.password, "alice", "wonder.land@example.com", "bob", "")
			if tc.want == nil {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var e *password.PolicyError
			if !errors.As(err, &e) || !errors.Is(err, password.ErrWeak) {
				t.Fatalf("got error %v", err)
			}
			if !slices.Equal(e.Violations, tc.want) {
				t.Fatalf("got %v, want %v", e.Violations, tc.want)
			}
		})
	}
}

// The SHA-1 of "password" is 5BAA61E4C9B93F3F0682250B6CF8331B7EE68FD8.
const suffix = "1E4C9B93F3F0682250B6CF8331B7EE68FD8"

func pwnedServer(t *testing.T, status int, body string) password.PwnedPasswords {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/range/5BAA6" || r.Header.Get("Add-Padding") != "true" {
			t.Errorf("unexpected request %s %v", r.URL, r.Header)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return password.PwnedPasswords{URL: s.URL + "/range/"}
}

func TestPwnedPasswords(t *testing.T) {
	const other = "0018A45C4D1DEF81644B54AB7F969B88D65:1\r\n"
	for name, tc := range map[string]struct {
		body string
		want bool
	}{
		"breached": {other + suffix + ":3861493\r\n", true},
		"unknown":  {other, false},
		"padding":  {suffix + ":0\r\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pwnedServer(t, 200, tc.body).Breached(t.Context(), "password")
			if err != nil || got != tc.want {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestPolicyBreaches(t *testing.T) {
	policy := password.Policy{MinLength: 8, Breaches: pwnedServer(t, 200, suffix+":5")}
	var e *password.PolicyError
	if err := policy.Check(t.Context(), "password"); !errors.As(err, &e) || e.Violations[0] != password.Breached {
		t.Fatalf("got %v", err)
	}

	// A failed check is not reported as a weak password.
	policy.Breaches = pwnedServer(t, 503, "")
	if err := policy.Check(t.Context(), "password"); err == nil || errors.Is(err, password.ErrWeak) {
		t.Fatalf("got %v", err)
	}

	// The service is not asked about passwords that fail anyway.
	policy.Breaches = breachFunc(func() { t.Error("unexpected breach check") })
	wantErr(t, policy.Check(t.Context(), "short"), password.ErrWeak)
}

type breachFunc func()

func (f breachFunc) Breached(context.Context, string) (bool, error) { f(); return false, nil }
