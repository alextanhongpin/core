package idempotent_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/alextanhongpin/core/dsync/idempotent"
	"github.com/alextanhongpin/dbtx/testing/redistest"
	redis "github.com/redis/go-redis/v9"
)

type userKey struct{}

// authenticate stands in for your own authentication middleware.
func authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, "user-1")))
	})
}

// A client that repeats a payment with the same Idempotency-Key is charged once.
func ExampleNewMiddleware() {
	rdb := redis.NewClient(&redis.Options{Addr: redistest.Addr()})
	defer rdb.Close()
	rdb.FlushDB(context.Background()) // start clean so the example is repeatable

	mw, err := idempotent.NewMiddleware(idempotent.MiddlewareConfig{
		Idempotent: idempotent.MustNewWithRedis(rdb),
		Scope: func(r *http.Request) (string, error) {
			user, ok := r.Context().Value(userKey{}).(string)
			if !ok {
				return "", errors.New("not authenticated")
			}
			return "payments:" + user, nil
		},
		OnError: func(r *http.Request, err error) { log.Print(err) },
	})
	if err != nil {
		panic(err)
	}

	charges := 0
	mux := http.NewServeMux()
	mux.Handle("POST /charges", authenticate(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		charges++
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, "charge-%d", charges)
	}))))

	for _, body := range []string{`{"cents":500}`, `{"cents":500}`, `{"cents":999}`} {
		r := httptest.NewRequest(http.MethodPost, "/charges", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", "order-42")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		fmt.Printf("%d %s replayed=%q\n", w.Code, strings.TrimSpace(w.Body.String()), w.Header().Get("Idempotent-Replayed"))
	}
	// Output:
	// 201 charge-1 replayed=""
	// 201 charge-1 replayed="true"
	// 422 Idempotency-Key was already used for a different request replayed=""
}
