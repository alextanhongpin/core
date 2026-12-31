package email_test

import (
	"testing"

	"github.com/alextanhongpin/core/types/email"
)

// Regression: quoted local parts could hold line breaks and other control
// characters, which allow header injection when the address is put in a mail.
func TestIsValidRejectsControlCharacters(t *testing.T) {
	for _, s := range []string{
		"\"a\r\n b\"@example.com",
		"\"a\rb\"@example.com",
		"\"a\\\rb\"@example.com",
		"\"a\tb\"@example.com",
		"\"a\x01b\"@example.com",
		"\"a\x7fb\"@example.com",
	} {
		if email.IsValid(s) {
			t.Errorf("IsValid(%q) = true", s)
		}
	}
	if !email.IsValid(`"a b"@example.com`) {
		t.Error("a quoted space should stay valid")
	}
}
