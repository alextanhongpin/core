package passkey

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// maxBodySize is far above the size of a real response, which is a few KiB.
const maxBodySize = 64 << 10

//go:embed client.js
var clientJS []byte

var (
	// ErrUnauthenticated is returned by HandlerConfig.CurrentUser when nobody
	// is logged in. The handler replies 401.
	ErrUnauthenticated = errors.New("passkey: unauthenticated")

	errCrossOrigin = errors.New("passkey: cross-origin request")
)

// HandlerConfig connects the HTTP endpoints to the application.
type HandlerConfig struct {
	// Service is required.
	Service *Service
	// CurrentUser returns the logged-in user, who is about to add a passkey.
	// It returns ErrUnauthenticated if there is none. Required.
	CurrentUser func(r *http.Request) (User, error)
	// OnLogin runs after a successful login. It starts the application's
	// session for c.UserID, for example by setting a cookie or writing a token
	// as JSON. If it returns an error it must not have written a response.
	// Required.
	OnLogin func(w http.ResponseWriter, r *http.Request, c *Credential) error
	// OnRegister runs after a passkey is stored, under the same rules as
	// OnLogin. By default the handler replies 204.
	OnRegister func(w http.ResponseWriter, r *http.Request, c *Credential) error
	// OnError is told about every failed request, for logging. Clients only
	// receive a short code.
	OnError func(r *http.Request, err error)
	// InsecureCookies allows the ceremony cookies on plain HTTP. Use it only
	// for local development, in browsers that refuse Secure cookies there.
	InsecureCookies bool
}

type handler struct {
	HandlerConfig
}

// NewHandler returns a handler for these routes. Mount it under a prefix with
// http.StripPrefix.
//
//	POST /register/begin   options for navigator.credentials.create
//	POST /register/finish  the result of create, as JSON
//	POST /login/begin      options for navigator.credentials.get
//	POST /login/finish     the result of get, as JSON
//	GET  /client.js        an ES module that calls the routes above
//
// Browsers may call it only from the same origin or from Config.Origins.
// Errors are {"error": "<code>"}.
func NewHandler(cfg HandlerConfig) (http.Handler, error) {
	if cfg.Service == nil || cfg.CurrentUser == nil || cfg.OnLogin == nil {
		return nil, errors.New("passkey: Service, CurrentUser and OnLogin are required")
	}
	h := &handler{cfg}

	protection := http.NewCrossOriginProtection()
	for _, origin := range cfg.Service.webOrigins {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			return nil, fmt.Errorf("passkey: %w", err)
		}
	}
	protection.SetDenyHandler(h.wrap(func(http.ResponseWriter, *http.Request) error {
		return errCrossOrigin
	}))

	mux := http.NewServeMux()
	mux.Handle("POST /register/begin", h.wrap(h.beginRegistration))
	mux.Handle("POST /register/finish", h.wrap(h.finishRegistration))
	mux.Handle("POST /login/begin", h.wrap(h.beginLogin))
	mux.Handle("POST /login/finish", h.wrap(h.finishLogin))
	mux.HandleFunc("GET /client.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(clientJS)
	})

	return protection.Handler(mux), nil
}

func (h *handler) beginRegistration(w http.ResponseWriter, r *http.Request) error {
	user, err := h.CurrentUser(r)
	if err != nil {
		return err
	}
	ceremony, err := h.Service.BeginRegistration(r.Context(), user)
	if err != nil {
		return err
	}

	return h.writeCeremony(w, kindRegistration, ceremony)
}

func (h *handler) finishRegistration(w http.ResponseWriter, r *http.Request) error {
	user, err := h.CurrentUser(r)
	if err != nil {
		return err
	}
	token, body, err := h.readResponse(w, r, kindRegistration)
	if err != nil {
		return err
	}
	credential, err := h.Service.FinishRegistration(r.Context(), user.ID, token, body)
	if err != nil {
		return err
	}
	if h.OnRegister != nil {
		return h.OnRegister(w, r, credential)
	}
	w.WriteHeader(http.StatusNoContent)

	return nil
}

func (h *handler) beginLogin(w http.ResponseWriter, r *http.Request) error {
	ceremony, err := h.Service.BeginLogin(r.Context())
	if err != nil {
		return err
	}

	return h.writeCeremony(w, kindLogin, ceremony)
}

func (h *handler) finishLogin(w http.ResponseWriter, r *http.Request) error {
	token, body, err := h.readResponse(w, r, kindLogin)
	if err != nil {
		return err
	}
	credential, err := h.Service.FinishLogin(r.Context(), token, body)
	if err != nil {
		return err
	}

	return h.OnLogin(w, r, credential)
}

func (h *handler) writeCeremony(w http.ResponseWriter, kind string, c *Ceremony) error {
	http.SetCookie(w, h.cookie(kind, c.Token, int(h.Service.timeout.Seconds())))
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(c.Options)

	return nil
}

// readResponse returns the ceremony token and the request body, and clears the
// cookie because a ceremony can be finished only once.
func (h *handler) readResponse(w http.ResponseWriter, r *http.Request, kind string) (string, []byte, error) {
	cookie, err := r.Cookie(h.cookie(kind, "", 0).Name)
	if err != nil {
		return "", nil, ErrInvalidSession
	}
	http.SetCookie(w, h.cookie(kind, "", -1))

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))
	if err != nil {
		return "", nil, fmt.Errorf("%w: read body: %w", ErrVerification, err)
	}

	return cookie.Value, body, nil
}

func (h *handler) cookie(kind, value string, maxAge int) *http.Cookie {
	name := "passkey-" + kind
	if !h.InsecureCookies {
		// Browsers accept this prefix only from the host itself over HTTPS, so
		// a subdomain cannot plant a ceremony.
		name = "__Host-" + name
	}

	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   !h.InsecureCookies,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}
}

func (h *handler) wrap(next func(http.ResponseWriter, *http.Request) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		err := next(w, r)
		if err == nil {
			return
		}
		if h.OnError != nil {
			h.OnError(r, err)
		}

		status, code := errorStatus(err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
	})
}

func errorStatus(err error) (int, string) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return http.StatusRequestEntityTooLarge, "body_too_large"
	case errors.Is(err, errCrossOrigin):
		return http.StatusForbidden, "cross_origin"
	case errors.Is(err, ErrUnauthenticated):
		return http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, ErrInvalidSession):
		return http.StatusBadRequest, "invalid_session"
	case errors.Is(err, ErrUnknownCredential):
		return http.StatusUnauthorized, "unknown_credential"
	case errors.Is(err, ErrVerification), errors.Is(err, ErrClonedAuthenticator):
		return http.StatusUnauthorized, "verification_failed"
	case errors.Is(err, ErrCredentialExists):
		return http.StatusConflict, "credential_exists"
	default:
		return http.StatusInternalServerError, "internal"
	}
}
