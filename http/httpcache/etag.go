package httpcache

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// ETagConfig configures NewETag. The zero value is ready to use.
type ETagConfig struct {
	// MaxBytes is the largest body to buffer. Larger responses are streamed
	// unchanged. Default 1 MiB.
	MaxBytes int
}

// NewETag returns HTTP middleware that adds an ETag to 200 responses to GET and
// HEAD, and answers 304 Not Modified if it matches If-None-Match.
//
//   - An ETag set by the handler is kept and compared.
//   - Generated ETags are weak, because an outer middleware may still compress
//     the body.
//   - Responses over MaxBytes, flushed by the handler or announcing trailers are
//     streamed unchanged.
//
// The handler still runs for every request: this saves bandwidth, not work.
func NewETag(cfg ETagConfig) (func(http.Handler) http.Handler, error) {
	if cfg.MaxBytes < 0 {
		return nil, errors.New("httpcache: MaxBytes cannot be negative")
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = defaultMaxBytes
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			// Read now, in case the handler changes the request.
			head, ifNoneMatch := r.Method == http.MethodHead, strings.Join(r.Header.Values("If-None-Match"), ",")
			ew := &etagWriter{ResponseWriter: w, max: cfg.MaxBytes}
			// If the handler panics, the buffer is dropped and an outer recovery
			// middleware can still send a clean error.
			next.ServeHTTP(ew, r)
			ew.finish(head, ifNoneMatch)
		})
	}, nil
}

// MustNewETag is like NewETag but panics on error. Use it for startup
// configuration that is known to be valid.
func MustNewETag(cfg ETagConfig) func(http.Handler) http.Handler {
	mw, err := NewETag(cfg)
	if err != nil {
		panic(err)
	}
	return mw
}

// etagWriter holds back a 200 response until finish, or until it is committed
// because it cannot be buffered.
type etagWriter struct {
	http.ResponseWriter
	max       int
	header    http.Header // Copy taken by WriteHeader(200), nil before.
	body      []byte
	committed bool // Everything now goes straight to ResponseWriter.
}

func (w *etagWriter) WriteHeader(code int) {
	switch {
	case w.committed:
		w.ResponseWriter.WriteHeader(code)
	case w.header != nil:
		// Superfluous call.
	case informational(code):
		w.ResponseWriter.WriteHeader(code)
	case code != http.StatusOK || len(w.Header().Values("Trailer")) > 0:
		w.committed = true
		w.ResponseWriter.WriteHeader(code)
	default:
		w.header = w.Header().Clone()
	}
}

func (w *etagWriter) Write(p []byte) (int, error) {
	if !w.committed && w.header == nil {
		w.WriteHeader(http.StatusOK)
	}
	if !w.committed {
		if len(p) <= w.max-len(w.body) {
			w.body = append(w.body, p...)
			return len(p), nil
		}
		if err := w.commit(); err != nil {
			return 0, err
		}
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap supports http.ResponseController. Flush and Hijack are implemented
// here because they must not overtake the buffer.
func (w *etagWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *etagWriter) Flush() { _ = w.FlushError() }

func (w *etagWriter) FlushError() error {
	if !w.committed && w.header == nil {
		w.WriteHeader(http.StatusOK)
	}
	if !w.committed {
		if err := w.commit(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *etagWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if !w.committed && w.header != nil {
		if err := w.commit(); err != nil {
			return nil, nil, err
		}
	}
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.committed = true
	}
	return conn, rw, err
}

// commit sends the buffered 200 response.
func (w *etagWriter) commit() error {
	w.sendHeader(http.StatusOK)
	body := w.body
	w.body = nil
	if len(body) == 0 {
		return nil
	}
	_, err := w.ResponseWriter.Write(body)
	return err
}

// sendHeader sends the headers as they were when the handler called
// WriteHeader. Later changes are dropped, as they are without this middleware,
// except for trailers.
func (w *etagWriter) sendHeader(code int) {
	w.committed = true
	live := w.Header()
	maps.DeleteFunc(live, func(k string, _ []string) bool {
		return !strings.HasPrefix(k, http.TrailerPrefix)
	})
	maps.Copy(live, w.header)
	w.ResponseWriter.WriteHeader(code)
}

func (w *etagWriter) finish(head bool, ifNoneMatch string) {
	if !w.committed && w.header == nil {
		w.WriteHeader(http.StatusOK)
	}
	if w.committed {
		return
	}
	// A HEAD handler may skip the body, which would give another ETag than GET.
	if w.header.Get("ETag") == "" && !(head && len(w.body) == 0) && lengthMatches(w.header, len(w.body)) {
		sum := sha256.Sum256(w.body)
		w.header.Set("ETag", `W/"`+hex.EncodeToString(sum[:16])+`"`)
	}
	if !matchETag(ifNoneMatch, w.header.Get("ETag")) {
		_ = w.commit() // The client is gone; there is nobody to tell.
		return
	}
	// The same headers as http.ServeContent drops.
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Encoding"} {
		w.header.Del(k)
	}
	if w.header.Get("ETag") != "" {
		w.header.Del("Last-Modified")
	}
	w.sendHeader(http.StatusNotModified)
}

// matchETag reports whether the If-None-Match value matches etag, using weak
// comparison. It stops at the first malformed entry.
func matchETag(ifNoneMatch, etag string) bool {
	etag = strings.TrimPrefix(etag, "W/")
	for {
		ifNoneMatch = strings.TrimLeft(ifNoneMatch, " \t,")
		if strings.HasPrefix(ifNoneMatch, "*") {
			return true
		}
		// ETags may contain commas, so look for the quotes instead.
		rest, ok := strings.CutPrefix(strings.TrimPrefix(ifNoneMatch, "W/"), `"`)
		if !ok {
			return false
		}
		tag, rest, ok := strings.Cut(rest, `"`)
		if !ok {
			return false
		}
		if etag == `"`+tag+`"` {
			return true
		}
		ifNoneMatch = rest
	}
}

// informational reports whether code is a 1xx that a final status follows.
func informational(code int) bool {
	return code >= 100 && code < 200 && code != http.StatusSwitchingProtocols
}

// lengthMatches reports whether n is the declared Content-Length, if any. If it
// is not, the handler stopped early.
func lengthMatches(h http.Header, n int) bool {
	declared := h.Get("Content-Length")
	return declared == "" || declared == strconv.Itoa(n)
}
