package passkey_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/security/passkey"
)

type server struct {
	*httptest.Server
	user   *passkey.User
	errs   []error
	client *http.Client
}

func newServer(t *testing.T) *server {
	t.Helper()
	svc, _ := setup(t)
	s := &server{}
	h, err := passkey.NewHandler(passkey.HandlerConfig{
		Service: svc,
		CurrentUser: func(*http.Request) (passkey.User, error) {
			if s.user == nil {
				return passkey.User{}, passkey.ErrUnauthenticated
			}
			return *s.user, nil
		},
		OnLogin: func(w http.ResponseWriter, _ *http.Request, c *passkey.Credential) error {
			_, err := w.Write(c.UserID)
			return err
		},
		OnError: func(_ *http.Request, err error) { s.errs = append(s.errs, err) },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/auth/", http.StripPrefix("/auth", h))
	s.Server = httptest.NewTLSServer(mux)
	t.Cleanup(s.Close)
	s.client = s.Client()
	s.client.Jar, _ = cookiejar.New(nil)
	return s
}

func (s *server) post(t *testing.T, path, body, from string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, s.URL+"/auth/"+path, strings.NewReader(body))
	if from != "" {
		req.Header.Set("Origin", from)
	}
	res, err := s.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(b)
}

func wantStatus(t *testing.T, res *http.Response, body string, status int, contains string) {
	t.Helper()
	if res.StatusCode != status || !strings.Contains(body, contains) {
		t.Fatalf("got %d %s, want %d %s", res.StatusCode, body, status, contains)
	}
}

func TestHandlerFlow(t *testing.T) {
	s := newServer(t)
	d := newDevice(alice)

	res, body := s.post(t, "register/begin", "", origin)
	wantStatus(t, res, body, 401, "unauthenticated")

	s.user = &alice
	res, body = s.post(t, "register/begin", "", origin)
	wantStatus(t, res, body, 200, "challenge")
	c := res.Cookies()[0]
	if !strings.HasPrefix(c.Name, "__Host-") || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie = %+v", c)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("the challenge can be cached")
	}
	res, body = s.post(t, "register/finish", string(d.create(t, []byte(body))), origin)
	wantStatus(t, res, body, 204, "")

	s.user = nil
	_, body = s.post(t, "login/begin", "", origin)
	response := string(d.get(t, []byte(body)))
	res, body = s.post(t, "login/finish", response, origin)
	wantStatus(t, res, body, 200, string(alice.ID))

	// The cookie was cleared.
	res, body = s.post(t, "login/finish", response, origin)
	wantStatus(t, res, body, 400, "invalid_session")
}

func TestHandlerErrors(t *testing.T) {
	s := newServer(t)

	res, body := s.post(t, "login/begin", "", "https://evil.com")
	wantStatus(t, res, body, 403, "cross_origin")

	// A native app sends no Origin header.
	res, body = s.post(t, "login/begin", "", "")
	wantStatus(t, res, body, 200, "challenge")
	res, body = s.post(t, "login/finish", strings.Repeat(" ", 100<<10), "")
	wantStatus(t, res, body, 413, "body_too_large")

	s.post(t, "login/begin", "", "")
	res, body = s.post(t, "login/finish", "{}", "")
	wantStatus(t, res, body, 401, `{"error":"verification_failed"}`)

	if len(s.errs) != 3 || !errors.Is(s.errs[2], passkey.ErrVerification) {
		t.Fatalf("OnError got %v", s.errs)
	}
}

func TestHandlerHidesInternalErrors(t *testing.T) {
	svc, store := setup(t)
	store.err = errors.New("secret detail")
	h, err := passkey.NewHandler(passkey.HandlerConfig{
		Service:     svc,
		CurrentUser: func(*http.Request) (passkey.User, error) { return alice, nil },
		OnLogin:     func(http.ResponseWriter, *http.Request, *passkey.Credential) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/register/begin", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}

func TestNewHandlerRequiresConfig(t *testing.T) {
	if _, err := passkey.NewHandler(passkey.HandlerConfig{}); err == nil {
		t.Fatal("want an error")
	}
}
