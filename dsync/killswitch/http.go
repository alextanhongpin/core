package killswitch

import (
	"net/http"
	"strconv"
	"time"
)

// Middleware returns HTTP middleware that answers 503 Service Unavailable with
// a Retry-After header while name is switched off. The operator's reason is not
// sent. Requests that are already in the handler are not interrupted.
//
// It panics if name is empty.
func (s *Switches) Middleware(name string) func(http.Handler) http.Handler {
	if name == "" {
		panic(ErrEmptyName)
	}
	// Round up so that a fraction of a second does not become 0.
	seconds := (s.cfg.RetryAfter-1)/time.Second + 1
	retryAfter := strconv.FormatInt(int64(seconds), 10)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.IsOff(name) {
				w.Header().Set("Retry-After", retryAfter)
				http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
