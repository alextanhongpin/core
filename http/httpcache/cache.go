package httpcache

import (
	"bufio"
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CacheConfig configures NewCache. Store and TTL are required.
type CacheConfig struct {
	// Store keeps the responses, for example a *MemoryStore.
	Store Store

	// TTL is how long a response is served from the cache. A shorter lifetime in
	// the response's Cache-Control or Expires header wins. There is no default,
	// because only you know how stale a response may be.
	TTL time.Duration

	// KeyFunc returns the cache key. It must cover everything the response
	// depends on, except headers that the response lists in Vary. If it returns
	// an empty key, the request bypasses the cache. Default DefaultKey.
	KeyFunc func(*http.Request) string

	// MaxBytes is the largest body to store. Default 1 MiB.
	MaxBytes int

	// Timeout bounds the time a request spends reading from the Store, and
	// again writing to it. Default 100ms. The Store must honor its context.
	Timeout time.Duration

	// OnError, if set, is called synchronously when the Store fails or returns
	// data that cannot be decoded. The request continues as a miss either way.
	// It must be safe for concurrent use.
	OnError func(context.Context, error)
}

func (c CacheConfig) withDefaults() CacheConfig {
	if c.KeyFunc == nil {
		c.KeyFunc = DefaultKey
	}
	if c.MaxBytes == 0 {
		c.MaxBytes = defaultMaxBytes
	}
	if c.Timeout == 0 {
		c.Timeout = 100 * time.Millisecond
	}
	return c
}

func (c CacheConfig) validate() error {
	if c.Store == nil {
		return errors.New("httpcache: cache needs a Store")
	}
	if c.TTL <= 0 {
		return errors.New("httpcache: cache needs a positive TTL")
	}
	if c.MaxBytes < 0 || c.Timeout < 0 {
		return errors.New("httpcache: MaxBytes and Timeout cannot be negative")
	}
	return nil
}

// DefaultKey returns a key made of the request's host, path and raw query. Each
// part is quoted, so that different requests cannot share a key.
func DefaultKey(r *http.Request) string {
	return fmt.Sprintf("%q %q %q", r.Host, r.URL.EscapedPath(), r.URL.RawQuery)
}

// NewCache returns HTTP middleware that caches responses to public GET
// requests. Only use it for responses that are the same for every user.
//
//   - Requests with an Authorization, Cookie or Range header or with a body
//     bypass the cache, as do methods other than GET and HEAD.
//   - HEAD is answered from a cached GET, but never stored.
//   - Only complete 200 responses within MaxBytes are stored, and none with
//     Set-Cookie, Vary: *, trailers, or Cache-Control private, no-store or
//     no-cache.
//   - Other Vary headers become part of the key.
//
// Every response gets an X-Cache header: HIT, MISS or BYPASS. Hits also get an
// Age header.
func NewCache(cfg CacheConfig) (func(http.Handler) http.Handler, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	c := &cache{cfg: cfg}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c.serve(w, r, next)
		})
	}, nil
}

// MustNewCache is like NewCache but panics on error. Use it for startup
// configuration that is known to be valid.
func MustNewCache(cfg CacheConfig) func(http.Handler) http.Handler {
	mw, err := NewCache(cfg)
	if err != nil {
		panic(err)
	}
	return mw
}

type cache struct{ cfg CacheConfig }

// entry is what the Store holds, encoded with gob: either a response, or only
// the Vary names needed to find the response under its variantKey.
type entry struct {
	Vary   []string
	Stored time.Time
	Header http.Header
	Body   []byte
}

func (c *cache) serve(w http.ResponseWriter, r *http.Request, next http.Handler) {
	key := ""
	if cacheable(r) {
		key = c.cfg.KeyFunc(r)
	}
	if key == "" {
		w.Header().Set("X-Cache", "BYPASS")
		next.ServeHTTP(w, r)
		return
	}
	ctx := r.Context()
	if e := c.load(ctx, key, r.Header); e != nil {
		e.replay(w)
		return
	}
	w.Header().Set("X-Cache", "MISS")
	if r.Method == http.MethodHead {
		next.ServeHTTP(w, r)
		return
	}

	// Copy the request headers, in case the handler changes them.
	reqHeader := r.Header.Clone()
	cw := &cacheWriter{ResponseWriter: w, cfg: &c.cfg, outer: w.Header().Clone()}
	next.ServeHTTP(cw, r) // Nothing below runs if this panics.
	if cw.finish() && ctx.Err() == nil {
		c.save(ctx, key, reqHeader, cw)
	}
}

func cacheable(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		r.ContentLength == 0 && // The key does not cover a body.
		len(r.Header.Values("Authorization")) == 0 &&
		len(r.Header.Values("Cookie")) == 0 &&
		len(r.Header.Values("Range")) == 0
}

// The prefixes keep a KeyFunc that returns user input from forging a variant key.
func primaryKey(key string) string { return "httpcache:key:" + key }

func variantKey(key string, vary []string, reqHeader http.Header) string {
	var b strings.Builder
	fmt.Fprintf(&b, "httpcache:vary:%q", key)
	for _, name := range vary {
		fmt.Fprintf(&b, " %q=%q", name, reqHeader.Values(name))
	}
	return b.String()
}

// load returns the stored response, or nil.
func (c *cache) load(ctx context.Context, key string, reqHeader http.Header) *entry {
	storeCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	e, err := c.get(storeCtx, primaryKey(key))
	if e != nil && len(e.Vary) > 0 {
		e, err = c.get(storeCtx, variantKey(key, e.Vary, reqHeader))
	}
	c.report(ctx, err)
	return e
}

func (c *cache) get(ctx context.Context, key string) (*entry, error) {
	data, ok, err := c.cfg.Store.Get(ctx, key)
	if err != nil || !ok {
		return nil, err
	}
	e := new(entry)
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(e); err != nil {
		return nil, fmt.Errorf("httpcache: decode entry: %w", err)
	}
	return e, nil
}

func (c *cache) save(ctx context.Context, key string, reqHeader http.Header, cw *cacheWriter) {
	storeCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	e := entry{Stored: time.Now(), Header: cw.header, Body: cw.body}
	if len(cw.vary) == 0 {
		c.report(ctx, c.set(storeCtx, primaryKey(key), e, cw.ttl))
		return
	}
	err := c.set(storeCtx, variantKey(key, cw.vary, reqHeader), e, cw.ttl)
	if err == nil {
		err = c.set(storeCtx, primaryKey(key), entry{Vary: cw.vary}, cw.ttl)
	}
	c.report(ctx, err)
}

func (c *cache) set(ctx context.Context, key string, e entry, ttl time.Duration) error {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(e); err != nil {
		return fmt.Errorf("httpcache: encode entry: %w", err)
	}
	return c.cfg.Store.Set(ctx, key, buf.Bytes(), ttl)
}

// report passes on err, unless it is only the client that is gone.
func (c *cache) report(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil && c.cfg.OnError != nil {
		c.cfg.OnError(ctx, err)
	}
}

// replay sends the stored response, next to the headers that outer middleware
// set for this request.
func (e *entry) replay(w http.ResponseWriter) {
	h := w.Header()
	for k, v := range e.Header {
		h[k] = append(h[k], v...)
	}
	h.Set("X-Cache", "HIT")
	h.Set("Age", strconv.Itoa(max(int(time.Since(e.Stored)/time.Second), 0)))
	h.Set("Content-Length", strconv.Itoa(len(e.Body)))
	w.WriteHeader(http.StatusOK)
	// For HEAD, net/http discards the body but still derives headers from it.
	_, _ = w.Write(e.Body)
}

// cacheWriter passes the response through and keeps a copy of it while it may
// be stored.
type cacheWriter struct {
	http.ResponseWriter
	cfg   *CacheConfig
	outer http.Header // Set before the handler ran, so not part of its response.

	wroteHeader bool
	storable    bool
	ttl         time.Duration
	vary        []string
	header      http.Header
	body        []byte
}

func (w *cacheWriter) WriteHeader(code int) {
	switch {
	case informational(code):
	case !w.wroteHeader:
		w.wroteHeader = true
		if code == http.StatusOK {
			w.capture()
		}
	case code != http.StatusOK:
		// Too late to change the status, but the handler failed halfway, for
		// example because an inner recovery middleware caught a panic.
		w.storable = false
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *cacheWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	if w.storable {
		if err != nil || n != len(p) || len(p) > w.cfg.MaxBytes-len(w.body) {
			w.storable, w.body = false, nil
		} else {
			w.body = append(w.body, p...)
		}
	}
	return n, err
}

// Unwrap supports http.ResponseController. Flush and Hijack are implemented
// here because both affect what may be stored.
func (w *cacheWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *cacheWriter) Flush() { _ = w.FlushError() }

func (w *cacheWriter) FlushError() error {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *cacheWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.wroteHeader, w.storable = true, false
	}
	return conn, rw, err
}

// finish reports whether the response is complete and may be stored.
func (w *cacheWriter) finish() bool {
	if !w.wroteHeader {
		w.capture() // net/http sends an empty 200.
	}
	if !w.storable || !lengthMatches(w.header, len(w.body)) {
		return false
	}
	for k := range w.Header() {
		if strings.HasPrefix(k, http.TrailerPrefix) {
			return false
		}
	}
	return true
}

// capture decides from the headers of a 200 response whether to store it, and
// keeps those that the handler added.
func (w *cacheWriter) capture() {
	live := w.Header()
	all := make(http.Header, len(live)) // With canonical names.
	added := make(http.Header, len(live))
	for k, v := range live {
		name := http.CanonicalHeaderKey(k)
		all[name] = append(all[name], v...)
		outer := w.outer[k]
		if len(v) < len(outer) || !slices.Equal(v[:len(outer)], outer) {
			return // Replaced, so the result may depend on the outer value.
		}
		if len(v) > len(outer) {
			added[k] = slices.Clone(v[len(outer):])
		}
	}
	for k := range w.outer {
		if _, ok := live[k]; !ok {
			return // Removed, which a hit could not repeat.
		}
	}
	delete(added, "Connection")

	var ok bool
	if w.vary, ok = varyNames(all); !ok {
		return
	}
	if w.ttl = lifetime(all, w.cfg.TTL); w.ttl <= 0 {
		return
	}
	if len(all["Set-Cookie"]) > 0 || len(all["Trailer"]) > 0 {
		return
	}
	w.header, w.storable = added, true
}

// varyNames returns the sorted header names in Vary, or false for "*".
func varyNames(h http.Header) ([]string, bool) {
	var names []string
	for name := range strings.SplitSeq(strings.Join(h["Vary"], ","), ",") {
		switch name = strings.TrimSpace(name); name {
		case "":
		case "*":
			return nil, false
		default:
			names = append(names, http.CanonicalHeaderKey(name))
		}
	}
	slices.Sort(names)
	return slices.Compact(names), true
}

// lifetime returns how long a response may be stored, at most ttl. It is zero
// or less if the headers forbid it or cannot be understood.
func lifetime(h http.Header, ttl time.Duration) time.Duration {
	maxAge, sMaxAge := -1, -1
	for directive := range strings.SplitSeq(strings.Join(h["Cache-Control"], ","), ",") {
		name, value, _ := strings.Cut(directive, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		switch name {
		case "private", "no-store", "no-cache":
			return 0
		case "max-age", "s-maxage":
			seconds, err := strconv.Atoi(strings.Trim(value, `" `))
			if err != nil || seconds < 0 {
				return 0
			}
			seconds = min(seconds, 1<<31-1) // Fits in a Duration.
			if name == "max-age" {
				maxAge = seconds
			} else {
				sMaxAge = seconds
			}
		}
	}
	if sMaxAge >= 0 { // Meant for shared caches, so it wins.
		return min(ttl, time.Duration(sMaxAge)*time.Second)
	}
	if maxAge >= 0 {
		return min(ttl, time.Duration(maxAge)*time.Second)
	}
	if expires := h["Expires"]; len(expires) > 0 {
		t, err := http.ParseTime(expires[0])
		if err != nil {
			return 0
		}
		return min(ttl, time.Until(t))
	}
	return ttl
}
