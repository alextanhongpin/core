package webhook_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/http/webhook"
	"github.com/stretchr/testify/assert"
)

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
})

func TestWebhookIgnoresProviderHeaders(t *testing.T) {
	// Regression: X-Hub-Signature-256 and X-Signature-256 were accepted, but
	// checked against this package's "<id>.<ts>.<body>" scheme, so real
	// GitHub/Stripe signatures never verified while the package claimed to
	// support them.
	body := []byte(`{"message":"hello"}`)
	secret := []byte("supersecret12345")
	content := webhook.NewPayload(body)

	r := httptest.NewRequest("POST", "/webhook", bytes.NewReader(body))
	r.Header.Set("X-Webhook-Id", content.ID)
	r.Header.Set("X-Webhook-Timestamp", fmt.Sprint(content.At.UnixNano()))
	r.Header.Set("X-Hub-Signature-256", fmt.Sprintf("sha256=%x", content.Sign(secret)))

	err := webhook.Verify(r, webhook.DefaultConfig(secret))
	assert.ErrorIs(t, err, webhook.ErrMissingHeader)
}

func TestWebhookInvalidSignatureUsesErrorHandler(t *testing.T) {
	// Regression: a wrong signature skipped ErrorHandler and wrote a bare 401.
	body := []byte(`{}`)
	r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
	webhook.NewPayload(body).SignRequest(r, []byte("other"))

	var got error
	h := webhook.HandlerWithConfig(ok, webhook.Config{
		Secrets: [][]byte{[]byte("secret")},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			got = err
			w.WriteHeader(http.StatusForbidden)
		},
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.ErrorIs(t, got, webhook.ErrInvalidSignature)
}

func TestWebhookBodyLimit(t *testing.T) {
	// Regression: the whole body was read into memory without a limit.
	body := bytes.Repeat([]byte("a"), 100)
	secret := []byte("secret")
	r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
	webhook.NewPayload(body).SignRequest(r, secret)

	h := webhook.HandlerWithConfig(ok, webhook.Config{Secrets: [][]byte{secret}, MaxBodySize: 10})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
}

func TestWebhookChecksHeadersBeforeBody(t *testing.T) {
	r := httptest.NewRequest("POST", "/", errReader{})
	r.Header.Set("X-Webhook-Id", "id")
	r.Header.Set("X-Webhook-Timestamp", "not-a-number")

	err := webhook.Verify(r, webhook.DefaultConfig([]byte("secret")))
	assert.ErrorIs(t, err, webhook.ErrInvalidTimestamp)
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("body must not be read") }

func TestWebhookRejectsEmptySecret(t *testing.T) {
	for _, secret := range [][]byte{nil, {}} {
		p := webhook.NewPayload([]byte("body"))
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("body"))
		p.SignRequest(r, secret)
		err := webhook.Verify(r, webhook.DefaultConfig(secret))
		if !errors.Is(err, webhook.ErrInvalidSignature) {
			t.Errorf("secret %#v: got %v, want ErrInvalidSignature", secret, err)
		}
	}
}

type countingReader struct {
	io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.n += n
	return n, err
}

func TestWebhookMaxBodySizeBoundsRead(t *testing.T) {
	const limit = 1024
	for _, size := range []int{limit, limit + 1, 1 << 20} {
		body := strings.Repeat("x", size)
		src := &countingReader{Reader: strings.NewReader(body)}
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		webhook.NewPayload([]byte(body)).SignRequest(r, []byte("secret"))
		r.Body = io.NopCloser(src)
		r.ContentLength = -1 // chunked

		cfg := webhook.DefaultConfig([]byte("secret"))
		cfg.MaxBodySize = limit
		err := webhook.Verify(r, cfg)
		if tooLarge := size > limit; errors.Is(err, webhook.ErrBodyTooLarge) != tooLarge || (!tooLarge && err != nil) {
			t.Errorf("size %d: got %v", size, err)
		}
		if src.n > limit+1 {
			t.Errorf("size %d: read %d bytes, limit %d", size, src.n, limit)
		}
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != body {
			t.Errorf("size %d: body not restored: %d bytes, %v", size, len(got), err)
		}
	}
}

func TestWebhookOuterBodyLimit(t *testing.T) {
	const body = "a body over the outer limit"
	secret := []byte("secret")
	for _, limit := range []int64{0, 1024} { // the default limit and a lower one
		cfg := webhook.DefaultConfig(secret)
		cfg.MaxBodySize = limit
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		webhook.NewPayload([]byte(body)).SignRequest(r, secret)

		w := httptest.NewRecorder()
		http.MaxBytesHandler(webhook.HandlerWithConfig(ok, cfg), 8).ServeHTTP(w, r)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("MaxBodySize %d: status = %d, want 413", limit, w.Code)
		}
	}
}
