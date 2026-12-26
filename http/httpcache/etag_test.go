package httpcache_test

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/http/httpcache"
)

func send(h http.Handler, method string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/", nil)
	for i := 0; i < len(header); i += 2 {
		r.Header.Add(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func write(body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < len(header); i += 2 {
			w.Header().Add(header[i], header[i+1])
		}
		io.WriteString(w, body)
	}
}

func TestETagMatch(t *testing.T) {
	generated := send(httpcache.MustNewETag(httpcache.ETagConfig{})(write("hello")), "GET").Header().Get("ETag")
	if !strings.HasPrefix(generated, `W/"`) {
		t.Fatalf("generated ETag = %q", generated)
	}
	tests := []struct {
		name, etag  string
		ifNoneMatch []string
		status      int
	}{
		{"no header", "", nil, 200},
		{"generated", "", []string{generated}, 304},
		{"generated compared as strong", "", []string{strings.TrimPrefix(generated, "W/")}, 304},
		{"other", "", []string{`"other"`}, 200},
		{"star", "", []string{"*"}, 304},
		{"handler", `"v1"`, []string{`"v1"`}, 304},
		{"handler strong, client weak", `"v1"`, []string{`W/"v1"`}, 304},
		{"handler weak, client strong", `W/"v1"`, []string{`"v1"`}, 304},
		{"list", `"v1"`, []string{`"v0", W/"v1"`}, 304},
		{"comma inside tag", `"b"`, []string{`"a,b", "b"`}, 304},
		{"part of a tag", `"b"`, []string{`"a,b"`}, 200},
		{"several headers", `"v1"`, []string{`"v0"`, `"v1"`}, 304},
		{"malformed", `"v1"`, []string{`v1`}, 200},
		{"unterminated", `"v1"`, []string{`"v1`}, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := httpcache.MustNewETag(httpcache.ETagConfig{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.etag != "" {
					w.Header().Set("ETag", tt.etag)
				}
				write("hello", "Content-Type", "text/x", "Content-Length", "5", "Cache-Control", "max-age=1", "Vary", "Accept")(w, r)
			}))
			var header []string
			for _, v := range tt.ifNoneMatch {
				header = append(header, "If-None-Match", v)
			}
			rec := send(h, "GET", header...)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			wantETag, wantBody, wantType, wantLength := tt.etag, "hello", "text/x", "5"
			if wantETag == "" {
				wantETag = generated
			}
			if tt.status == 304 {
				wantBody, wantType, wantLength = "", "", ""
			}
			for k, want := range map[string]string{
				"ETag": wantETag, "Cache-Control": "max-age=1", "Vary": "Accept",
				"Content-Type": wantType, "Content-Length": wantLength,
			} {
				if got := rec.Header().Get(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
			if rec.Body.String() != wantBody {
				t.Errorf("body = %q, want %q", rec.Body, wantBody)
			}
		})
	}
}

func TestETagNotAdded(t *testing.T) {
	tests := []struct {
		name, method string
		status       int
		handler      http.HandlerFunc
		body         string
	}{
		{"POST", "POST", 200, write("hello"), "hello"},
		{"not found", "GET", 404, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "gone", 404) }, "gone\n"},
		{"over the limit", "GET", 200, write("0123456789"), "0123456789"},
		{"over the limit in parts", "GET", 200, func(w http.ResponseWriter, r *http.Request) {
			write("012345")(w, r)
			write("6789")(w, r)
			write("ab")(w, r)
		}, "0123456789ab"},
		{"HEAD without a body", "HEAD", 200, func(w http.ResponseWriter, r *http.Request) {}, ""},
		{"shorter than declared", "GET", 200, write("hello", "Content-Length", "6"), "hello"},
		{"trailers", "GET", 200, write("hello", "Trailer", "X-Sum"), "hello"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := httpcache.MustNewETag(httpcache.ETagConfig{MaxBytes: 8})(tt.handler)
			rec := send(h, tt.method, "If-None-Match", `"x"`)
			if rec.Code != tt.status || rec.Body.String() != tt.body || rec.Header().Get("ETag") != "" {
				t.Errorf("got %d %q, ETag %q", rec.Code, rec.Body, rec.Header().Get("ETag"))
			}
		})
	}
}

func TestETagNoWriteHeader(t *testing.T) {
	h := httpcache.MustNewETag(httpcache.ETagConfig{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	etag := send(h, "GET").Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag for an empty 200")
	}
	if rec := send(h, "GET", "If-None-Match", etag); rec.Code != 304 {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestETagLateHeadersDropped(t *testing.T) {
	h := httpcache.MustNewETag(httpcache.ETagConfig{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Early", "1")
		w.WriteHeader(200)
		w.Header().Set("X-Early", "2")
		w.Header().Set("X-Late", "1")
		w.WriteHeader(500)
	}))
	rec := send(h, "GET")
	if rec.Code != 200 || rec.Header().Get("X-Early") != "1" || rec.Header().Get("X-Late") != "" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestETagPanicSendsNothing(t *testing.T) {
	h := httpcache.MustNewETag(httpcache.ETagConfig{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "partial")
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic was swallowed")
			}
			rec.WriteHeader(500) // Recovery middleware.
		}()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	}()
	if rec.Code != 500 || rec.Body.Len() != 0 {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
}

// TestResponseController checks both writers on a real connection: flushed data
// arrives while the handler is still running, in order, after a 103.
func TestResponseController(t *testing.T) {
	middlewares := map[string]func(http.Handler) http.Handler{
		"etag":  httpcache.MustNewETag(httpcache.ETagConfig{}),
		"cache": newCache(t, httpcache.CacheConfig{}),
	}
	for name, mw := range middlewares {
		t.Run(name+" flush", func(t *testing.T) {
			received := make(chan struct{})
			srv := httptest.NewServer(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Link", "</a.css>")
				w.WriteHeader(http.StatusEarlyHints)
				io.WriteString(w, "first ")
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
				<-received
				io.WriteString(w, "second")
			})))
			defer srv.Close()
			hints := 0
			ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
				Got1xxResponse: func(int, textproto.MIMEHeader) error { hints++; return nil },
			})
			req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
			res, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			first := make([]byte, 6)
			_, err = io.ReadFull(res.Body, first)
			close(received)
			if err != nil {
				t.Fatal(err)
			}
			rest, err := io.ReadAll(res.Body)
			if err != nil || string(first)+string(rest) != "first second" || hints != 1 || res.StatusCode != 200 {
				t.Fatalf("got %d %q, %d hints, %v", res.StatusCode, string(first)+string(rest), hints, err)
			}
			if etag := res.Header.Get("ETag"); etag != "" {
				t.Errorf("ETag = %q", etag)
			}
			if name == "cache" { // Neither the 103 nor the flush prevents storing.
				res, err := srv.Client().Get(srv.URL)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				body, _ := io.ReadAll(res.Body)
				if res.Header.Get("X-Cache") != "HIT" || string(body) != "first second" {
					t.Errorf("got %q, X-Cache %q", body, res.Header.Get("X-Cache"))
				}
			}
		})
		t.Run(name+" hijack", func(t *testing.T) {
			srv := httptest.NewServer(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\nraw")
			})))
			defer srv.Close()
			for range 2 {
				res, err := srv.Client().Get(srv.URL)
				if err != nil {
					t.Fatal(err)
				}
				body, _ := io.ReadAll(bufio.NewReader(res.Body))
				res.Body.Close()
				if string(body) != "raw" { // The second time too: nothing was stored.
					t.Fatalf("body = %q", body)
				}
			}
		})
	}
}

func TestETagInvalidConfig(t *testing.T) {
	if _, err := httpcache.NewETag(httpcache.ETagConfig{MaxBytes: -1}); err == nil {
		t.Error("negative MaxBytes accepted")
	}
}
