package password

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	pwnedURL = "https://api.pwnedpasswords.com/range/"
	// maxPwnedResponse is far above the size of a real response, under 100 KiB.
	maxPwnedResponse = 1 << 20
)

// PwnedPasswords is a BreachChecker that asks the free Have I Been Pwned
// service. Only the first 5 characters of the password's SHA-1 hash are sent,
// which many thousands of other passwords share.
type PwnedPasswords struct {
	// Client defaults to a client with a timeout of 3 seconds.
	Client *http.Client
	// URL defaults to the public service. Set it to use a mirror; it must end
	// with a slash.
	URL string
}

var defaultPwnedClient = &http.Client{Timeout: 3 * time.Second}

// Breached implements BreachChecker.
func (p PwnedPasswords) Breached(ctx context.Context, password string) (bool, error) {
	// The service is defined in terms of SHA-1. It protects nothing here.
	sum := sha1.Sum([]byte(password))
	digest := strings.ToUpper(hex.EncodeToString(sum[:]))
	prefix, suffix := digest[:5], digest[5:]

	url, client := p.URL, p.Client
	if url == "" {
		url = pwnedURL
	}
	if client == nil {
		client = defaultPwnedClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+prefix, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", "go-password-policy")
	// Padding hides the prefix from someone who watches the response size.
	req.Header.Set("Add-Padding", "true")

	res, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Errorf("pwned passwords: unexpected status %s", res.Status)
	}

	// Each line is "<rest of the hash>:<count>". Padding has a count of 0.
	lines := bufio.NewScanner(io.LimitReader(res.Body, maxPwnedResponse))
	for lines.Scan() {
		hash, count, ok := strings.Cut(strings.TrimSpace(lines.Text()), ":")
		if ok && strings.EqualFold(hash, suffix) {
			return count != "0", nil
		}
	}

	return false, lines.Err()
}
