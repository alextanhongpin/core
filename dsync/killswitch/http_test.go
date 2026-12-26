package killswitch_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alextanhongpin/core/dsync/killswitch"
)

func TestMiddleware(t *testing.T) {
	for _, tt := range []struct {
		retryAfter time.Duration
		want       string
	}{
		{0, "30"},
		{time.Millisecond, "1"},
		{2 * time.Second, "2"},
		{2*time.Second + 1, "3"},
	} {
		s, _ := replica(t, killswitch.Config{RetryAfter: tt.retryAfter})
		h := s.Middleware("checkout")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		get := func() *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			return rec
		}

		must(t, s.TurnOff(t.Context(), "search", "")) // Another switch.
		if rec := get(); rec.Code != http.StatusNoContent || rec.Header().Get("Retry-After") != "" {
			t.Errorf("on: status = %d, header = %v", rec.Code, rec.Header())
		}
		must(t, s.TurnOff(t.Context(), "checkout", "INC-42"))
		rec := get()
		if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != tt.want {
			t.Errorf("off: status = %d, Retry-After = %q, want 503 and %q", rec.Code, rec.Header().Get("Retry-After"), tt.want)
		}
		if strings.Contains(rec.Body.String(), "INC-42") {
			t.Errorf("the reason was sent: %q", rec.Body)
		}
		must(t, s.TurnOn(t.Context(), "checkout"))
		if rec := get(); rec.Code != http.StatusNoContent {
			t.Errorf("on again: status = %d", rec.Code)
		}
	}
}
