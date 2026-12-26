package httpcache_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/http/httpcache"
)

func newCache(t *testing.T, cfg httpcache.CacheConfig) func(http.Handler) http.Handler {
	t.Helper()
	if cfg.Store == nil {
		cfg.Store = httpcache.NewMemoryStore(0)
	}
	if cfg.TTL == 0 {
		cfg.TTL = time.Minute
	}
	mw, err := httpcache.NewCache(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return mw
}

func wantCache(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	if got := rec.Header().Get("X-Cache"); got != want {
		t.Errorf("X-Cache = %q, want %q", got, want)
	}
}

// counter answers with the number of calls so far.
func counter(header ...string) http.HandlerFunc {
	n := 0
	return func(w http.ResponseWriter, r *http.Request) {
		n++
		write(strconv.Itoa(n), header...)(w, r)
	}
}

func TestCacheHit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newCache(t, httpcache.CacheConfig{})(counter("Content-Type", "text/x", "X-Multi", "a", "X-Multi", "b"))
		wantCache(t, send(h, "GET"), "MISS")
		time.Sleep(59 * time.Second)
		rec := send(h, "GET")
		wantCache(t, rec, "HIT")
		if rec.Code != 200 || rec.Body.String() != "1" || rec.Header().Get("Content-Type") != "text/x" ||
			len(rec.Header().Values("X-Multi")) != 2 || rec.Header().Get("Age") != "59" {
			t.Errorf("got %d %q %v", rec.Code, rec.Body, rec.Header())
		}
		time.Sleep(time.Second)
		rec = send(h, "GET")
		wantCache(t, rec, "MISS")
		if rec.Body.String() != "2" {
			t.Errorf("body = %q", rec.Body)
		}
	})
}

func TestCacheBypass(t *testing.T) {
	mw := newCache(t, httpcache.CacheConfig{})
	h := mw(counter())
	send(h, "GET") // Would be a hit from here on.
	tests := []struct {
		name string
		req  *http.Request
	}{
		{"authorization", httptest.NewRequest("GET", "/", nil)},
		{"cookie", httptest.NewRequest("GET", "/", nil)},
		{"range", httptest.NewRequest("GET", "/", nil)},
		{"POST", httptest.NewRequest("POST", "/", nil)},
		{"body", httptest.NewRequest("GET", "/", strings.NewReader("q"))},
		{"HEAD authorization", httptest.NewRequest("HEAD", "/", nil)},
	}
	tests[0].req.Header.Set("Authorization", "Bearer x")
	tests[1].req.Header.Set("Cookie", "a=b")
	tests[2].req.Header.Set("Range", "bytes=0-1")
	tests[5].req.Header.Set("Authorization", "Bearer x")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, tt.req)
			wantCache(t, rec, "BYPASS")
			if rec.Body.String() == "1" {
				t.Error("served from the cache")
			}

			// The bypassed request must not store its response either.
			fresh := newCache(t, httpcache.CacheConfig{})(counter())
			fresh.ServeHTTP(httptest.NewRecorder(), tt.req)
			wantCache(t, send(fresh, "GET"), "MISS")
		})
	}
}

func TestCacheStorable(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string // X-Cache of the second request.
	}{
		{"plain", write("x"), "HIT"},
		{"no WriteHeader", func(http.ResponseWriter, *http.Request) {}, "HIT"},
		{"at the limit", write("01234567"), "HIT"},
		{"over the limit", write("012345678"), "MISS"},
		{"over the limit in parts", func(w http.ResponseWriter, r *http.Request) {
			write("01234567")(w, r)
			write("8")(w, r)
			write("9")(w, r)
		}, "MISS"},
		{"flushed", func(w http.ResponseWriter, r *http.Request) {
			write("a")(w, r)
			w.(http.Flusher).Flush()
			write("b")(w, r)
		}, "HIT"},
		{"failed halfway", func(w http.ResponseWriter, r *http.Request) {
			write("a")(w, r)
			http.Error(w, "b", 500)
		}, "MISS"},
		{"not found", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, "MISS"},
		{"no content", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }, "MISS"},
		{"set-cookie", write("x", "Set-Cookie", "a=b"), "MISS"},
		{"set-cookie lowercase", func(w http.ResponseWriter, r *http.Request) {
			w.Header()["set-cookie"] = []string{"a=b"}
		}, "MISS"},
		{"private", write("x", "Cache-Control", "private"), "MISS"},
		{"private with fields", write("x", "Cache-Control", `max-age=9, Private="a, b"`), "MISS"},
		{"no-store", write("x", "Cache-Control", "max-age=9,no-store"), "MISS"},
		{"no-cache in second header", write("x", "Cache-Control", "public", "Cache-Control", "no-cache"), "MISS"},
		{"public", write("x", "Cache-Control", "public, max-age=9"), "HIT"},
		{"max-age 0", write("x", "Cache-Control", "max-age=0"), "MISS"},
		{"max-age 0, s-maxage", write("x", "Cache-Control", "max-age=0, s-maxage=9"), "HIT"},
		{"max-age invalid", write("x", "Cache-Control", "max-age=soon"), "MISS"},
		{"expires past", write("x", "Expires", "0"), "MISS"},
		{"expires future", write("x", "Expires", now.Add(time.Hour).UTC().Format(http.TimeFormat)), "HIT"},
		{"vary star", write("x", "Vary", "Accept, *"), "MISS"},
		{"trailer", write("x", "Trailer", "X-Sum"), "MISS"},
		{"trailer prefix", func(w http.ResponseWriter, r *http.Request) {
			write("x")(w, r)
			w.Header().Set(http.TrailerPrefix+"X-Sum", "1")
		}, "MISS"},
		{"shorter than declared", write("x", "Content-Length", "2"), "MISS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCache(t, httpcache.CacheConfig{MaxBytes: 8})(tt.handler)
			first := send(h, "GET")
			wantCache(t, first, "MISS")
			second := send(h, "GET")
			wantCache(t, second, tt.want)
			if first.Body.String() != second.Body.String() || first.Code != second.Code {
				t.Errorf("first %d %q, second %d %q", first.Code, first.Body, second.Code, second.Body)
			}
		})
	}
}

func TestCacheMaxAgeShortensTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newCache(t, httpcache.CacheConfig{})(write("x", "Cache-Control", "max-age=5"))
		send(h, "GET")
		time.Sleep(4 * time.Second)
		wantCache(t, send(h, "GET"), "HIT")
		time.Sleep(time.Second)
		wantCache(t, send(h, "GET"), "MISS")
	})
}

func TestCacheVary(t *testing.T) {
	h := newCache(t, httpcache.CacheConfig{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := r.Header.Get("Accept-Language")
		r.Header.Set("Accept-Language", "changed") // Must not affect the key.
		write(body, "Vary", "accept-language", "Vary", "Accept")(w, r)
	}))
	for _, step := range []struct{ lang, want string }{
		{"en", "MISS"}, {"en", "HIT"}, {"de", "MISS"}, {"de", "HIT"}, {"en", "HIT"}, {"changed", "MISS"}, {"", "MISS"},
	} {
		rec := send(h, "GET", "Accept-Language", step.lang)
		wantCache(t, rec, step.want)
		if rec.Body.String() != step.lang {
			t.Errorf("body = %q, want %q", rec.Body, step.lang)
		}
	}
}

func TestCacheKey(t *testing.T) {
	h := newCache(t, httpcache.CacheConfig{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write(r.Host+" "+r.URL.EscapedPath()+" "+r.URL.RawQuery)(w, r)
	}))
	for _, url := range []string{
		"http://a/", "http://b/", "http://a/x", "http://a/x?y", "http://a/x%3Fy", "http://a/x?y=1", "http://a/x?y=2",
		"http://a/x/y", "http://a/x%2Fy", "http://a/%22%20%22",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
		if rec.Header().Get("X-Cache") != "MISS" {
			t.Errorf("%s was served %q", url, rec.Body)
		}
	}
}

func TestCacheKeyFunc(t *testing.T) {
	h := newCache(t, httpcache.CacheConfig{KeyFunc: func(r *http.Request) string {
		return r.Header.Get("X-Key")
	}})(counter())
	wantCache(t, send(h, "GET", "X-Key", "a"), "MISS")
	wantCache(t, send(h, "GET", "X-Key", "b"), "MISS")
	wantCache(t, send(h, "GET", "X-Key", "a"), "HIT")
	wantCache(t, send(h, "GET"), "BYPASS")
}

// TestCacheOuterHeaders checks that headers set by outer middleware for one
// request are not replayed to another.
func TestCacheOuterHeaders(t *testing.T) {
	tests := []struct {
		name    string
		outer   []string // Set to the request number if the value is "n".
		handler http.HandlerFunc
		want    string
		vary    int
	}{
		{"kept apart", []string{"X-Request-Id", "n"}, write("x"), "HIT", 0},
		{"added to", []string{"X-Request-Id", "n", "Vary", "Origin"}, write("x", "Vary", "Accept"), "HIT", 2},
		{"set-cookie", []string{"Set-Cookie", "n"}, write("x"), "MISS", 0},
		{"private", []string{"Cache-Control", "private"}, write("x"), "MISS", 0},
		{"replaced", []string{"X-Request-Id", "n"}, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Request-Id", "id-"+w.Header().Get("X-Request-Id"))
		}, "MISS", 0},
		{"removed", []string{"X-Request-Id", "n"}, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Del("X-Request-Id")
		}, "MISS", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := 0
			cached := newCache(t, httpcache.CacheConfig{})(tt.handler)
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n++
				for i := 0; i < len(tt.outer); i += 2 {
					value := tt.outer[i+1]
					if value == "n" {
						value = strconv.Itoa(n)
					}
					w.Header().Set(tt.outer[i], value)
				}
				cached.ServeHTTP(w, r)
			})
			send(h, "GET")
			rec := send(h, "GET")
			wantCache(t, rec, tt.want)
			if tt.want == "HIT" {
				if ids := rec.Header().Values("X-Request-Id"); len(ids) != 1 || ids[0] != "2" {
					t.Errorf("X-Request-Id = %q", ids)
				}
				if vary := rec.Header().Values("Vary"); len(vary) != tt.vary {
					t.Errorf("Vary = %q", vary)
				}
			}
		})
	}
}

func TestCacheHead(t *testing.T) {
	srv := httptest.NewServer(newCache(t, httpcache.CacheConfig{})(counter()))
	defer srv.Close()
	for _, step := range []struct{ method, want string }{
		{"HEAD", "MISS"}, {"GET", "MISS"}, {"HEAD", "HIT"}, {"GET", "HIT"},
	} {
		req, _ := http.NewRequest(step.method, srv.URL, nil)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if got := res.Header.Get("X-Cache"); got != step.want {
			t.Errorf("%s: X-Cache = %q, want %q", step.method, got, step.want)
		}
		if step.want == "HIT" && (res.ContentLength != 1 || res.Header.Get("Content-Type") == "") {
			t.Errorf("%s: length %d, headers %v", step.method, res.ContentLength, res.Header)
		}
		if (step.method == "HEAD") != (len(body) == 0) {
			t.Errorf("%s: body %q", step.method, body)
		}
	}
}

func TestCachePanicNotStored(t *testing.T) {
	calls := 0
	h := newCache(t, httpcache.CacheConfig{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		io.WriteString(w, "partial")
		if calls == 1 {
			panic("boom")
		}
	}))
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic was swallowed")
			}
		}()
		send(h, "GET")
	}()
	wantCache(t, send(h, "GET"), "MISS")
}

func TestCacheCancelledNotStored(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	h := newCache(t, httpcache.CacheConfig{OnError: func(_ context.Context, err error) { t.Error(err) }})(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "partial")
			cancel()
		}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/", nil))
	wantCache(t, send(h, "GET"), "MISS")
}

type failingWriter struct{ *httptest.ResponseRecorder }

func (failingWriter) Write(p []byte) (int, error) { return 0, errors.New("broken pipe") }

func TestCacheWriteErrorNotStored(t *testing.T) {
	h := newCache(t, httpcache.CacheConfig{})(write("x"))
	h.ServeHTTP(failingWriter{httptest.NewRecorder()}, httptest.NewRequest("GET", "/", nil))
	wantCache(t, send(h, "GET"), "MISS")
}

type fakeStore struct {
	get func(ctx context.Context) ([]byte, bool, error)
	set func(ctx context.Context) error
}

func (s fakeStore) Get(ctx context.Context, _ string) ([]byte, bool, error) { return s.get(ctx) }
func (s fakeStore) Set(ctx context.Context, _ string, _ []byte, _ time.Duration) error {
	return s.set(ctx)
}

func TestCacheStoreFailure(t *testing.T) {
	down := errors.New("store down")
	tests := []struct {
		name   string
		store  fakeStore
		errors int
		took   time.Duration
	}{
		{"error", fakeStore{
			func(context.Context) ([]byte, bool, error) { return nil, false, down },
			func(context.Context) error { return down },
		}, 2, 0},
		{"slow", fakeStore{
			func(ctx context.Context) ([]byte, bool, error) { <-ctx.Done(); return nil, false, ctx.Err() },
			func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
		}, 2, 20 * time.Millisecond},
		{"corrupt", fakeStore{
			func(context.Context) ([]byte, bool, error) { return []byte("junk"), true, nil },
			func(context.Context) error { return nil },
		}, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				errs := 0
				h := newCache(t, httpcache.CacheConfig{
					Store: tt.store, Timeout: 10 * time.Millisecond,
					OnError: func(context.Context, error) { errs++ },
				})(write("x"))
				start := time.Now()
				rec := send(h, "GET")
				wantCache(t, rec, "MISS")
				if rec.Code != 200 || rec.Body.String() != "x" || errs != tt.errors {
					t.Errorf("got %d %q, %d errors", rec.Code, rec.Body, errs)
				}
				if took := time.Since(start); took != tt.took {
					t.Errorf("took %s, want %s", took, tt.took)
				}
			})
		})
	}
}

// TestETagOverCache checks the recommended order: a hit is revalidated.
func TestETagOverCache(t *testing.T) {
	h := httpcache.MustNewETag(httpcache.ETagConfig{})(newCache(t, httpcache.CacheConfig{})(counter()))
	etag := send(h, "GET").Header().Get("ETag")
	rec := send(h, "GET", "If-None-Match", etag)
	wantCache(t, rec, "HIT")
	if rec.Code != 304 || rec.Body.Len() != 0 {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
}

func TestCacheInvalidConfig(t *testing.T) {
	store := httpcache.NewMemoryStore(0)
	for name, cfg := range map[string]httpcache.CacheConfig{
		"no store":          {TTL: 1},
		"no TTL":            {Store: store},
		"negative MaxBytes": {Store: store, TTL: 1, MaxBytes: -1},
		"negative Timeout":  {Store: store, TTL: 1, Timeout: -1},
	} {
		if _, err := httpcache.NewCache(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
