package idempotent_test

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	redis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"

	"github.com/alextanhongpin/core/dsync/idempotent"
	"github.com/alextanhongpin/dbtx/testing/redistest"
)

// userScope trusts a header, which only a test may do.
func userScope(r *http.Request) (string, error) { return r.Header.Get("X-User"), nil }

// newConfig isolates the test's keys by prefixing the scope with its name.
func newConfig(t *testing.T) idempotent.MiddlewareConfig {
	return idempotent.MiddlewareConfig{
		Idempotent: idempotent.MustNewWithRedis(redistest.Client(t)),
		Scope:      func(r *http.Request) (string, error) { return t.Name() + r.Header.Get("X-User"), nil },
		OnError:    func(_ *http.Request, err error) { t.Errorf("unexpected OnError: %v", err) },
	}
}

type call struct {
	method, target, key, user, body string
}

func (c call) request() *http.Request {
	r := httptest.NewRequest(cmp.Or(c.method, "POST"), cmp.Or(c.target, "/charges"), strings.NewReader(c.body))
	if c.key != "" {
		r.Header.Set("Idempotency-Key", c.key)
	}
	r.Header.Set("X-User", c.user)
	return r
}

func (c call) do(h http.Handler) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, c.request())
	return rec
}

// counting returns a handler that counts its runs and then calls fn.
func counting(fn http.HandlerFunc) (http.Handler, *atomic.Int64) {
	runs := new(atomic.Int64)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runs.Add(1)
		fn(w, r)
	}), runs
}

func created(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) }

func TestMiddlewareReplay(t *testing.T) {
	is := assert.New(t)
	next, runs := counting(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		is.NoError(err)
		is.Equal(int64(len(body)), r.ContentLength)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Location", "/charges/1")
		w.Header().Set("Set-Cookie", "session=secret")
		w.Header().Set("Connection", "close")
		w.Header().Set("X-Request-Id", "first")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("\xff\x00echo:"))
		_, _ = w.Write(body)
	})
	h := idempotent.MustNewMiddleware(newConfig(t))(next)

	first := call{key: "k", body: "amount=5"}.do(h)
	is.Equal(http.StatusCreated, first.Code)
	is.Equal("\xff\x00echo:amount=5", first.Body.String())
	is.Equal("session=secret", first.Header().Get("Set-Cookie"))
	is.Empty(first.Header().Get("Idempotent-Replayed"))

	second := call{key: "k", body: "amount=5"}.do(h)
	is.Equal(first.Code, second.Code)
	is.Equal(first.Body.String(), second.Body.String())
	is.Equal(http.Header{
		"Content-Type":        {"application/octet-stream"},
		"Location":            {"/charges/1"},
		"Idempotent-Replayed": {"true"},
	}, second.Header())
	is.Equal(int64(1), runs.Load())
}

// Neither credentials nor request bodies may end up in Redis.
func TestMiddlewareStoresNoSecrets(t *testing.T) {
	cfg := newConfig(t)
	client := redistest.Client(t)
	client.FlushDB(ctx)
	h := idempotent.MustNewMiddleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "cookie-secret")
	}))
	call{key: "k", body: "body-secret"}.do(h)

	keys := client.Keys(ctx, "idempotent:http:*").Val()
	if assert.Len(t, keys, 1) {
		val := client.Get(ctx, keys[0]).Val()
		assert.Contains(t, val, `"done":true`)
		assert.NotContains(t, val, "secret")
	}
}

func TestMiddlewareMismatch(t *testing.T) {
	next, runs := counting(created)
	h := idempotent.MustNewMiddleware(newConfig(t))(next)
	assert.Equal(t, 201, call{key: "k", target: "/charges?a=1", body: "x"}.do(h).Code)
	assert.Equal(t, 422, call{key: "k", target: "/charges?a=1", body: "y"}.do(h).Code)
	assert.Equal(t, 422, call{key: "k", target: "/charges?a=2", body: "x"}.do(h).Code)
	assert.Equal(t, int64(1), runs.Load())
}

// Requests that differ in scope, method, path or key never share a response,
// even when the parts concatenate to the same string.
func TestMiddlewareKeySeparation(t *testing.T) {
	calls := []call{
		{key: "k", user: "a"},
		{key: "k", user: "b"},
		{key: "k", user: "a", method: "PATCH"},
		{key: "k", user: "a", target: "/refunds"},
		{key: "k2", user: "a"},
		{key: "k", user: "aPOST"},
		{key: "k", user: "a", target: "/x/y"},
		{key: "k", user: "a", target: "/x%2Fy"},
		{key: "yk", user: "a", target: "/x/"},
	}
	next, runs := counting(created)
	h := idempotent.MustNewMiddleware(newConfig(t))(next)
	for _, c := range calls {
		rec := c.do(h)
		assert.Equal(t, 201, rec.Code, "%+v", c)
		assert.Empty(t, rec.Header().Get("Idempotent-Replayed"), "%+v", c)
	}
	assert.Equal(t, int64(len(calls)), runs.Load())
}

func TestMiddlewareRejectsBeforeRunning(t *testing.T) {
	fail := errors.New("no session")
	tests := map[string]struct {
		change  func(*idempotent.MiddlewareConfig)
		call    call
		status  int
		runs    int64
		onError bool
	}{
		"missing key":         {call: call{}, status: 400},
		"missing key allowed": {change: func(c *idempotent.MiddlewareConfig) { c.AllowMissingKey = true }, status: 201, runs: 2},
		"key too long":        {call: call{key: strings.Repeat("k", 256)}, status: 400},
		"longest key":         {call: call{key: strings.Repeat("k", 255)}, status: 201, runs: 1},
		"other method":        {call: call{method: "PUT", key: "k"}, status: 201, runs: 2},
		"configured method":   {change: func(c *idempotent.MiddlewareConfig) { c.Methods = []string{"PUT"} }, call: call{method: "PUT", key: "k"}, status: 201, runs: 1},
		"body at limit":       {change: func(c *idempotent.MiddlewareConfig) { c.MaxBodyBytes = 3 }, call: call{key: "k", body: "abc"}, status: 201, runs: 1},
		"body too large":      {change: func(c *idempotent.MiddlewareConfig) { c.MaxBodyBytes = 3 }, call: call{key: "k", body: "abcd"}, status: 413},
		"empty scope":         {change: func(c *idempotent.MiddlewareConfig) { c.Scope = userScope }, call: call{key: "k"}, status: 500, onError: true},
		"scope error": {change: func(c *idempotent.MiddlewareConfig) {
			c.Scope = func(*http.Request) (string, error) { return "x", fail }
		}, call: call{key: "k"}, status: 500, onError: true},
		"scope error, no key":    {change: func(c *idempotent.MiddlewareConfig) { c.Scope = userScope }, call: call{}, status: 400},
		"scope unused by others": {change: func(c *idempotent.MiddlewareConfig) { c.Scope = userScope }, call: call{method: "GET"}, status: 201, runs: 2},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := newConfig(t)
			var reported int
			cfg.OnError = func(*http.Request, error) { reported++ }
			if tc.change != nil {
				tc.change(&cfg)
			}
			next, runs := counting(created)
			h := idempotent.MustNewMiddleware(cfg)(next)
			for range 2 {
				assert.Equal(t, tc.status, tc.call.do(h).Code)
			}
			assert.Equal(t, tc.runs, runs.Load())
			assert.Equal(t, tc.onError, reported > 0)
		})
	}

	t.Run("empty or repeated key", func(t *testing.T) {
		cfg := newConfig(t)
		cfg.AllowMissingKey = true
		next, runs := counting(created)
		h := idempotent.MustNewMiddleware(cfg)(next)
		for _, keys := range [][]string{{""}, {"a", "b"}} {
			r := call{}.request()
			r.Header["Idempotency-Key"] = keys
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			assert.Equal(t, 400, rec.Code)
		}
		assert.Zero(t, runs.Load())
	})
}

func TestMiddlewareStoredStatuses(t *testing.T) {
	for status, stored := range map[int]bool{
		200: true, 204: true, 303: true, 400: true, 402: true, 404: true, 422: true,
		401: false, 403: false, 408: false, 409: false, 423: false, 425: false, 429: false,
		500: false, 502: false, 503: false,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			next, runs := counting(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
			h := idempotent.MustNewMiddleware(newConfig(t))(next)
			for i := range 2 {
				rec := call{key: "k"}.do(h)
				assert.Equal(t, status, rec.Code)
				assert.Equal(t, stored && i == 1, rec.Header().Get("Idempotent-Replayed") == "true")
			}
			assert.Equal(t, stored, runs.Load() == 1)
		})
	}
}

// Of many concurrent duplicates, in one process or several, one runs and the
// others get a 409 at once instead of waiting.
func TestMiddlewareConcurrentDuplicates(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 20)
	next, runs := counting(func(w http.ResponseWriter, _ *http.Request) {
		started <- struct{}{}
		<-release
		w.WriteHeader(http.StatusCreated)
	})
	replicas := []http.Handler{
		idempotent.MustNewMiddleware(newConfig(t))(next),
		idempotent.MustNewMiddleware(newConfig(t))(next),
	}

	const n = 20
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			rec := call{key: "k"}.do(replicas[i%2])
			if rec.Code == http.StatusConflict {
				assert.Equal(t, "1", rec.Header().Get("Retry-After"))
			}
			codes <- rec.Code
		})
	}
	<-started
	for range n - 1 {
		assert.Equal(t, http.StatusConflict, <-codes)
	}
	close(release)
	wg.Wait()
	assert.Equal(t, http.StatusCreated, <-codes)
	assert.Equal(t, int64(1), runs.Load())

	// Replays do not conflict with each other.
	for range n {
		wg.Go(func() { assert.Equal(t, http.StatusCreated, call{key: "k"}.do(replicas[0]).Code) })
	}
	wg.Wait()
	assert.Equal(t, int64(1), runs.Load())
}

func TestMiddlewarePanicReleasesKey(t *testing.T) {
	var panicked bool
	h := idempotent.MustNewMiddleware(newConfig(t))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		if !panicked {
			panicked = true
			panic(http.ErrAbortHandler)
		}
	}))
	rec := httptest.NewRecorder()
	assert.PanicsWithValue(t, http.ErrAbortHandler, func() { h.ServeHTTP(rec, call{key: "k"}.request()) })

	rec = call{key: "k"}.do(h)
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.Empty(t, rec.Header().Get("Idempotent-Replayed"))
}

func TestMiddlewareResponseTooLarge(t *testing.T) {
	cfg := newConfig(t)
	cfg.MaxResponseBytes = 3
	var reported []error
	cfg.OnError = func(_ *http.Request, err error) { reported = append(reported, err) }
	next, runs := counting(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "abcd") })
	h := idempotent.MustNewMiddleware(cfg)(next)

	rec := call{key: "k"}.do(h)
	assert.Equal(t, 200, rec.Code)
	assert.Equal(t, "abcd", rec.Body.String())
	if assert.Len(t, reported, 1) {
		assert.ErrorIs(t, reported[0], idempotent.ErrResponseTooLarge)
	}

	rec = call{key: "k"}.do(h)
	assert.Equal(t, http.StatusGone, rec.Code)
	assert.Equal(t, "true", rec.Header().Get("Idempotent-Replayed"))
	assert.Equal(t, int64(1), runs.Load())
}

// Something deletes the key while the handler runs: the response is lost for
// retries, but not for this client.
func TestMiddlewareLeaseLost(t *testing.T) {
	cfg := newConfig(t)
	client := redistest.Client(t)
	var reported []error
	cfg.OnError = func(_ *http.Request, err error) { reported = append(reported, err) }
	h := idempotent.MustNewMiddleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		client.FlushDB(ctx)
		w.WriteHeader(http.StatusCreated)
	}))
	assert.Equal(t, http.StatusCreated, call{key: "k"}.do(h).Code)
	if assert.Len(t, reported, 1) {
		assert.ErrorIs(t, reported[0], idempotent.ErrResponseNotStored)
		assert.ErrorIs(t, reported[0], idempotent.ErrLockConflict)
	}
}

// Redis goes away while the handler runs. The client gets the real response;
// retries are held off until the lease expires, and then run again.
func TestMiddlewareStoringFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newMemStore()
		store.beforeSwap = func(context.Context, bool) error { return errNetwork }
		var reported []error
		next, runs := counting(created)
		h := idempotent.MustNewMiddleware(idempotent.MiddlewareConfig{
			Idempotent: idempotent.MustNew(store),
			Scope:      userScope,
			LockTTL:    10 * time.Second,
			OnError:    func(_ *http.Request, err error) { reported = append(reported, err) },
		})(next)
		c := call{key: "k", user: "a"}

		assert.Equal(t, http.StatusCreated, c.do(h).Code)
		if assert.Len(t, reported, 1) {
			assert.ErrorIs(t, reported[0], idempotent.ErrResponseNotStored)
			assert.ErrorIs(t, reported[0], errNetwork)
		}
		assert.Equal(t, http.StatusConflict, c.do(h).Code)
		time.Sleep(10 * time.Second)
		assert.Equal(t, http.StatusCreated, c.do(h).Code)
		assert.Equal(t, int64(2), runs.Load())
	})
}

func TestMiddlewareRedisUnavailable(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	defer client.Close()
	var reported []error
	next, runs := counting(created)
	h := idempotent.MustNewMiddleware(idempotent.MiddlewareConfig{
		Idempotent: idempotent.MustNewWithRedis(client),
		Scope:      userScope,
		OnError:    func(_ *http.Request, err error) { reported = append(reported, err) },
	})(next)
	assert.Equal(t, http.StatusServiceUnavailable, call{key: "k", user: "a"}.do(h).Code)
	assert.Zero(t, runs.Load())
	if assert.Len(t, reported, 1) {
		assert.NotErrorIs(t, reported[0], idempotent.ErrResponseNotStored)
	}
}

// A client that disconnects neither cancels the handler nor loses the outcome.
func TestMiddlewareClientDisconnect(t *testing.T) {
	started, disconnected, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	next, runs := counting(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-disconnected
		assert.NoError(t, r.Context().Err())
		_, _ = io.WriteString(w, "charged")
	})
	h := idempotent.MustNewMiddleware(newConfig(t))(next)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		go func() {
			<-r.Context().Done() // the server noticed
			close(disconnected)
		}()
		h.ServeHTTP(w, r)
		close(done)
	}))
	defer srv.Close()

	cctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, srv.URL+"/charges", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Idempotency-Key", "k")
	go func() {
		<-started
		cancel()
	}()
	_, err = srv.Client().Do(req)
	assert.ErrorIs(t, err, context.Canceled)
	<-done

	rec := call{key: "k", body: "x"}.do(h)
	assert.Equal(t, "charged", rec.Body.String())
	assert.Equal(t, "true", rec.Header().Get("Idempotent-Replayed"))
	assert.Equal(t, int64(1), runs.Load())
}

// The deadline still applies, and a handler that gives up without answering
// must not be remembered as an empty 200.
func TestMiddlewareDeadlineWithoutResponse(t *testing.T) {
	cfg := newConfig(t)
	var reported []error
	cfg.OnError = func(_ *http.Request, err error) { reported = append(reported, err) }
	next, runs := counting(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	h := idempotent.MustNewMiddleware(cfg)(next)
	for range 2 {
		dctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, call{key: "k"}.request().WithContext(dctx))
		cancel()
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	}
	assert.Equal(t, int64(2), runs.Load())
	if assert.Len(t, reported, 2) {
		assert.ErrorIs(t, reported[0], idempotent.ErrResponseNotStored)
		assert.ErrorIs(t, reported[0], context.DeadlineExceeded)
	}
}

func TestMiddlewareStreamingUnsupported(t *testing.T) {
	h := idempotent.MustNewMiddleware(newConfig(t))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		assert.ErrorIs(t, http.NewResponseController(w).Flush(), http.ErrNotSupported)
		_, _, err := http.NewResponseController(w).Hijack()
		assert.ErrorIs(t, err, http.ErrNotSupported)
	}))
	call{key: "k"}.do(h)
}

func TestMiddlewareConfig(t *testing.T) {
	valid := idempotent.MiddlewareConfig{Idempotent: idempotent.MustNew(newMemStore()), Scope: userScope}
	_, err := idempotent.NewMiddleware(valid)
	assert.NoError(t, err)

	for name, change := range map[string]func(*idempotent.MiddlewareConfig){
		"no Idempotent":     func(c *idempotent.MiddlewareConfig) { c.Idempotent = nil },
		"no Scope":          func(c *idempotent.MiddlewareConfig) { c.Scope = nil },
		"lower case method": func(c *idempotent.MiddlewareConfig) { c.Methods = []string{"post"} },
		"negative body":     func(c *idempotent.MiddlewareConfig) { c.MaxBodyBytes = -1 },
		"negative response": func(c *idempotent.MiddlewareConfig) { c.MaxResponseBytes = -1 },
		"negative TTL":      func(c *idempotent.MiddlewareConfig) { c.LockTTL = -1 },
	} {
		cfg := valid
		change(&cfg)
		_, err := idempotent.NewMiddleware(cfg)
		assert.Error(t, err, name)
		assert.Panics(t, func() { idempotent.MustNewMiddleware(cfg) }, name)
	}
}
