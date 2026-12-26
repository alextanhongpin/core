package idempotent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	keyHeader      = "Idempotency-Key"
	replayedHeader = "Idempotent-Replayed"

	maxKeyLength        = 255
	defaultMaxBodyBytes = 1 << 20
)

var (
	// ErrResponseNotStored is reported to MiddlewareConfig.OnError when the
	// handler ran and the client got its response, but the response may not be
	// stored. A retry can run the handler again, usually once LockTTL has passed.
	ErrResponseNotStored = errors.New("idempotent: handler ran but its response was not stored")

	// ErrResponseTooLarge is reported to MiddlewareConfig.OnError when a
	// response exceeds MaxResponseBytes. The client got it, but retries get
	// 410 Gone. They do not run the handler again.
	ErrResponseTooLarge = errors.New("idempotent: response too large to store")

	// errStatusNotStored makes the lease be released without storing anything.
	errStatusNotStored = errors.New("idempotent: response status is not stored")
)

// replayHeaders are the only response headers stored and replayed. It is an
// allowlist so that cookies, hop-by-hop headers, request IDs and whatever outer
// middleware sets never end up in another response.
var replayHeaders = []string{
	"Cache-Control",
	"Content-Disposition",
	"Content-Encoding",
	"Content-Language",
	"Content-Location",
	"Content-Type",
	"Etag",
	"Last-Modified",
	"Link",
	"Location",
}

// MiddlewareConfig configures NewMiddleware. Idempotent and Scope are required.
type MiddlewareConfig struct {
	// Idempotent stores the responses.
	Idempotent *Idempotent

	// Scope returns the authenticated user or tenant. Keys are chosen by
	// clients, so without it one user could be sent another user's response.
	// Never derive it from unauthenticated input. If it returns an error or an
	// empty string, the request is rejected with a 500, so run authentication
	// before this middleware.
	//
	// Keys are separated by scope, method and path only. Add the service, host
	// or stripped path prefix to the scope if those also tell requests apart,
	// for example when several services share one Redis.
	Scope func(*http.Request) (string, error)

	// AllowMissingKey runs requests without an Idempotency-Key header
	// unprotected. By default they are rejected with a 400, so that a client
	// that forgot the header finds out before it retries.
	AllowMissingKey bool

	// Methods lists the methods to protect, in upper case. Others pass through.
	// Default POST and PATCH.
	Methods []string

	// LockTTL and KeepTTL are as in HandlerConfig. Default 10s and 24h.
	LockTTL time.Duration
	KeepTTL time.Duration

	// MaxBodyBytes limits the request body, which is read into memory. Larger
	// requests are rejected with a 413. Default 1 MiB.
	MaxBodyBytes int64

	// MaxResponseBytes limits the response body that is stored, not the one
	// that is sent. See ErrResponseTooLarge. Default 1 MiB.
	MaxResponseBytes int

	// OnError, if set, is called synchronously when Scope fails, when Redis
	// fails before the handler runs, and with ErrResponseNotStored or
	// ErrResponseTooLarge after it ran. The request body is already consumed.
	// It must be safe for concurrent use.
	OnError func(*http.Request, error)
}

func (c MiddlewareConfig) withDefaults() MiddlewareConfig {
	if len(c.Methods) == 0 {
		c.Methods = []string{http.MethodPost, http.MethodPatch}
	}
	if c.MaxBodyBytes == 0 {
		c.MaxBodyBytes = defaultMaxBodyBytes
	}
	if c.MaxResponseBytes == 0 {
		c.MaxResponseBytes = defaultMaxBodyBytes
	}
	c.Methods = slices.Clone(c.Methods)
	return c
}

func (c MiddlewareConfig) validate() error {
	if c.Idempotent == nil {
		return errors.New("idempotent: middleware needs an Idempotent")
	}
	if c.Scope == nil {
		return errors.New("idempotent: middleware needs a Scope")
	}
	for _, m := range c.Methods {
		if m == "" || m != strings.ToUpper(m) {
			return fmt.Errorf("idempotent: method %q must be in upper case", m)
		}
	}
	if c.MaxBodyBytes < 0 || c.MaxResponseBytes < 0 {
		return errors.New("idempotent: MaxBodyBytes and MaxResponseBytes cannot be negative")
	}
	return nil
}

// NewMiddleware returns HTTP middleware that runs a handler once per
// Idempotency-Key header and replays its response to retries, marked with
// "Idempotent-Replayed: true". Apply it once per route, inside authentication.
//
// Requests it answers itself:
//   - 400: the key is missing, empty, repeated or longer than 255 bytes.
//   - 409 with Retry-After: the first request with this key is still running.
//   - 410: the first request completed, but its response was too large to store.
//   - 413: the request body exceeds MaxBodyBytes.
//   - 422: the key was used for a different method, path, query or body.
//   - 503: Redis failed and the handler did not run, or the handler wrote no
//     response before its context ended.
//
// Responses are stored, except 5xx, 401, 403, 408, 409, 423, 425 and 429, after
// which a retry runs the handler again. A panic also stores nothing. Only
// headers that describe the content are replayed, never Set-Cookie.
//
// The handler's context keeps its values and deadline but is not canceled when
// the client disconnects, because that is when a retry is likely and the
// outcome is worth storing. It is canceled if the lease on the key is lost.
//
// Responses are buffered and sent after they are stored, so handlers cannot
// stream: http.Flusher, http.Hijacker and http.ResponseController do not work.
func NewMiddleware(cfg MiddlewareConfig) (func(http.Handler) http.Handler, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	ttls := HandlerConfig{LockTTL: cfg.LockTTL, KeepTTL: cfg.KeepTTL}.WithDefaults()
	if err := ttls.Validate(); err != nil {
		return nil, err
	}
	m := &middleware{cfg: cfg, ttls: ttls}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m.serve(w, r, next)
		})
	}, nil
}

// MustNewMiddleware is like NewMiddleware but panics on error. Use it for
// startup configuration that is known to be valid.
func MustNewMiddleware(cfg MiddlewareConfig) func(http.Handler) http.Handler {
	mw, err := NewMiddleware(cfg)
	if err != nil {
		panic(err)
	}
	return mw
}

type middleware struct {
	cfg  MiddlewareConfig
	ttls HandlerConfig
}

func (m *middleware) serve(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if !slices.Contains(m.cfg.Methods, r.Method) {
		next.ServeHTTP(w, r)
		return
	}
	keys := r.Header.Values(keyHeader)
	if len(keys) == 0 && m.cfg.AllowMissingKey {
		next.ServeHTTP(w, r)
		return
	}
	if len(keys) != 1 || keys[0] == "" || len(keys[0]) > maxKeyLength {
		http.Error(w, fmt.Sprintf("exactly one %s header of 1 to %d bytes is required", keyHeader, maxKeyLength), http.StatusBadRequest)
		return
	}

	scope, err := m.cfg.Scope(r)
	if err == nil && scope == "" {
		err = errors.New("empty scope")
	}
	if err != nil {
		m.onError(r, fmt.Errorf("idempotent: getting scope: %w", err))
		reject(w, http.StatusInternalServerError)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, m.cfg.MaxBodyBytes))
	if err != nil {
		status := http.StatusBadRequest
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			status = http.StatusRequestEntityTooLarge
		}
		reject(w, status)
		return
	}
	if r.Context().Err() != nil {
		// Nobody is waiting and nothing has happened yet.
		reject(w, http.StatusServiceUnavailable)
		return
	}

	// See NewMiddleware for why cancellation is dropped.
	ctx := context.WithoutCancel(r.Context())
	if deadline, ok := r.Context().Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}

	path := r.URL.EscapedPath()
	storageKey := "idempotent:http:" + digest(scope, r.Method, path, keys[0])
	fingerprint := digest(r.Method, path, r.URL.RawQuery, string(body))

	rec := &recorder{header: w.Header()}
	ran := false
	run := HandlerFunc[string, storedResponse](func(ctx context.Context, _ string) (storedResponse, error) {
		req := r.WithContext(ctx)
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
		next.ServeHTTP(rec, req)
		ran = true
		if rec.status == 0 {
			if ctx.Err() != nil {
				// Handlers often just return when their context ends. That is
				// not the empty 200 that net/http makes of it.
				return storedResponse{}, fmt.Errorf("handler wrote nothing and its context ended: %w", context.Cause(ctx))
			}
			rec.status = http.StatusOK
		}
		if !storable(rec.status) {
			return storedResponse{}, errStatusNotStored
		}
		return rec.stored(m.cfg.MaxResponseBytes), nil
	})

	res, _, err := m.cfg.Idempotent.do(ctx, storageKey, fingerprint, run, m.ttls, false)
	switch {
	case ran:
		// Side effects may have happened, so the client gets the handler's
		// response whether or not it was stored.
		switch {
		case errors.Is(err, errStatusNotStored):
		case err != nil:
			m.onError(r, fmt.Errorf("%w: %w", ErrResponseNotStored, err))
		case res.TooLarge:
			m.onError(r, fmt.Errorf("%w: %d bytes", ErrResponseTooLarge, rec.body.Len()))
		}
		if rec.status == 0 {
			// The context ended first. An empty 200 would look like success.
			reject(w, http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(rec.status)
		_, _ = w.Write(rec.body.Bytes())
	case errors.Is(err, ErrRequestInFlight):
		w.Header().Set("Retry-After", "1")
		http.Error(w, "a request with this "+keyHeader+" is still running", http.StatusConflict)
	case errors.Is(err, ErrRequestMismatch):
		http.Error(w, keyHeader+" was already used for a different request", http.StatusUnprocessableEntity)
	case err != nil:
		m.onError(r, err)
		reject(w, http.StatusServiceUnavailable)
	default:
		res.replay(w)
	}
}

func (m *middleware) onError(r *http.Request, err error) {
	if m.cfg.OnError != nil {
		m.cfg.OnError(r, err)
	}
}

func reject(w http.ResponseWriter, status int) {
	http.Error(w, http.StatusText(status), status)
}

// storable reports whether a response is final. The others tell the client to
// try the same request again later or with other credentials.
func storable(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestTimeout,
		http.StatusConflict, http.StatusLocked, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return status < 500
}

// digest hashes parts, each prefixed with its length so that moving bytes from
// one part to the next changes the result.
func digest(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		_ = binary.Write(h, binary.BigEndian, uint64(len(p)))
		_, _ = io.WriteString(h, p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// storedResponse is the JSON form of a response in Redis.
type storedResponse struct {
	Status   int         `json:"status"`
	Header   http.Header `json:"header,omitempty"`
	Body     []byte      `json:"body,omitempty"`
	TooLarge bool        `json:"too_large,omitempty"` // Header and Body are left out
}

func (s storedResponse) replay(w http.ResponseWriter) {
	w.Header().Set(replayedHeader, "true")
	if s.TooLarge {
		http.Error(w, "the request already completed, but its response was too large to keep", http.StatusGone)
		return
	}
	for name, values := range s.Header {
		w.Header()[name] = values
	}
	w.WriteHeader(s.Status)
	_, _ = w.Write(s.Body)
}

// recorder buffers a response. It deliberately has no Unwrap, Flush or Hijack.
type recorder struct {
	header http.Header // of the real ResponseWriter
	status int         // 0 until written
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if status < 100 || status > 999 {
		// Like net/http, and before anything is stored.
		panic(fmt.Sprintf("idempotent: invalid WriteHeader code %v", status))
	}
	// Informational responses are dropped; only the final one counts.
	if r.status == 0 && status >= 200 {
		r.status = status
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.body.Write(b)
}

func (r *recorder) stored(maxBytes int) storedResponse {
	if r.body.Len() > maxBytes {
		return storedResponse{Status: r.status, TooLarge: true}
	}
	res := storedResponse{Status: r.status, Header: http.Header{}, Body: r.body.Bytes()}
	for _, name := range replayHeaders {
		if values := r.header.Values(name); len(values) > 0 {
			res.Header[name] = slices.Clone(values)
		}
	}
	return res
}
