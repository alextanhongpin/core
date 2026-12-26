package throttle

import (
	"context"
	"net/http"
)

// HTTP limits how many requests next handles at once. A request that is not
// admitted gets 503 Service Unavailable with Retry-After: 1.
//
// A request holds its slot until next returns, so leave out long-lived ones
// such as WebSockets and server-sent events. Leave out health checks too, or an
// overloaded process looks dead and is restarted.
func HTTP(next http.Handler, t throttler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := t.Do(r.Context(), func(ctx context.Context) error {
			next.ServeHTTP(w, r)
			return nil
		})
		if err != nil {
			// next never fails, so it did not run.
			w.Header().Set("Retry-After", "1")
			http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		}
	})
}
