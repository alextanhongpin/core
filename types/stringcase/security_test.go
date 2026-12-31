package stringcase

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Regression: every way to peel initialisms off either end was explored
// separately, so a word made of n initialisms took about 2^n steps.
func TestTokenizeManyInitialisms(t *testing.T) {
	for _, tc := range []struct {
		name string
		n    int
	}{{"short", 24}, {"long", 200}} {
		t.Run(tc.name, func(t *testing.T) {
			done := make(chan []string, 1)
			go func() { done <- Tokenize(strings.Repeat("ID", tc.n), DefaultInitialisms) }()
			select {
			case got := <-done:
				if want := slices.Repeat([]string{"id"}, tc.n); !slices.Equal(got, want) {
					t.Fatalf("got %q", got)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Tokenize did not finish in 5s")
			}
		})
	}
}
