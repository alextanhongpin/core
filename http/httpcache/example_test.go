package httpcache_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/alextanhongpin/core/http/chain"
	"github.com/alextanhongpin/core/http/httpcache"
)

func Example() {
	products := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println("handler runs") // The expensive part.
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `["guitar","piano"]`)
	})
	h := chain.Handler(products,
		httpcache.MustNewETag(httpcache.ETagConfig{}), // Outermost, so that it also covers hits.
		httpcache.MustNewCache(httpcache.CacheConfig{
			Store: httpcache.NewMemoryStore(16 << 20),
			TTL:   time.Minute,
		}),
	)

	get := func(etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/products", nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		fmt.Println(rec.Code, rec.Header().Get("X-Cache"), rec.Body)
		return rec
	}
	first := get("")
	get("")
	get(first.Header().Get("ETag"))

	// Output:
	// handler runs
	// 200 MISS ["guitar","piano"]
	// 200 HIT ["guitar","piano"]
	// 304 HIT
}
