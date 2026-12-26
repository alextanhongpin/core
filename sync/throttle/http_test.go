package throttle_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alextanhongpin/core/sync/throttle"
)

func TestHTTP(t *testing.T) {
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	h := throttle.HTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			close(started)
			<-release
		case "/panic":
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusNoContent)
	}), throttle.MustNew(throttle.Config{Limit: 1}))
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	go func() {
		defer close(done)
		get("/slow")
	}()
	<-started
	if rec := get("/"); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "1" {
		t.Errorf("busy: status = %d, Retry-After = %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	close(release)
	<-done

	func() {
		defer func() {
			if recover() != http.ErrAbortHandler {
				t.Error("panic was swallowed")
			}
		}()
		get("/panic")
	}()
	if rec := get("/"); rec.Code != http.StatusNoContent {
		t.Errorf("idle: status = %d: slot was not released", rec.Code)
	}
}
