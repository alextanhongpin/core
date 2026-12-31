package webhook_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alextanhongpin/core/http/webhook"
	"github.com/stretchr/testify/assert"
)

// Regression: "<id>.<timestamp>.<body>" is ambiguous when the ID has a dot. An
// old request whose body starts with "<digits>." verified again with a new
// timestamp, and a different ID and body, under its original signature.
func TestWebhookRejectsShiftedFields(t *testing.T) {
	secret := []byte("supersecret12345")
	now := time.Now().UnixNano()
	old := &webhook.Payload{
		ID:   "a",
		At:   time.Now().Add(-24 * time.Hour),
		Body: fmt.Appendf(nil, "%d.body", now),
	}

	r := httptest.NewRequest("POST", "/", strings.NewReader("body"))
	old.SignRequest(r, secret)
	r.Header.Set("X-Webhook-Id", fmt.Sprintf("a.%d", old.At.UnixNano()))
	r.Header.Set("X-Webhook-Timestamp", fmt.Sprint(now))

	err := webhook.Verify(r, webhook.DefaultConfig(secret))
	assert.ErrorContains(t, err, "invalid ID")
}
