package urls_test

import (
	"net/url"
	"testing"

	"github.com/alextanhongpin/core/types/urls"
)

// Regression: ".." segments were compared as written, so a URL that a client
// or server resolves to a path outside root counted as below it.
func TestIsScopedPrefixDotSegments(t *testing.T) {
	root, _ := url.Parse("https://example.com/docs")
	for path, want := range map[string]bool{
		"/docs/a..b":              true,
		"/docs/...":               true,
		"/docs/../admin":          false,
		"/docs/..":                false,
		"/docs/%2e%2E/admin":      false,
		"/docs/.%2e/admin":        false,
		"/docs/%2e%2e%2fadmin":    false,
		"/docs/a/..%5c..%5cadmin": false,
	} {
		u, err := url.Parse("https://example.com" + path)
		if err != nil {
			t.Fatal(err)
		}
		if got := urls.IsScopedPrefix(root, u); got != want {
			t.Errorf("IsScopedPrefix(%q) = %t, want %t", path, got, want)
		}
	}
}
