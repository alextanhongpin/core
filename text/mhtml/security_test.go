package mhtml_test

import (
	"strings"
	"testing"
)

// Regression: a large part with a short Content-Location was copied for every
// match, so a small archive expanded without limit.
func TestReadLimitsExpansion(t *testing.T) {
	big := "Content-Type: text/css\r\nContent-Location: x\r\n\r\n" + strings.Repeat("b", 100<<10)
	refs := strings.Repeat("x", 2000) // 2000 * 133 KiB = 260 MiB
	html := "Content-Type: text/html\r\n\r\n"

	t.Run("root", func(t *testing.T) {
		if got, _, err := read(t, archive("", html+refs, big)); err == nil {
			t.Fatalf("got %d MiB, want an error", len(got)>>20)
		}
	})
	t.Run("frame", func(t *testing.T) {
		frame := "Content-Type: text/html\r\nContent-Location: frame\r\n\r\n" + refs
		if got, _, err := read(t, archive("", html+"frame", big, frame)); err == nil {
			t.Fatalf("got %d MiB, want an error", len(got)>>20)
		}
	})
}
