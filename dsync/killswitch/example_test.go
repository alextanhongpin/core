package killswitch_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/alextanhongpin/core/dsync/killswitch"
	"github.com/alextanhongpin/dbtx/testing/redistest"
	redis "github.com/redis/go-redis/v9"
)

// The example runs against the Redis container started in TestMain.
// In your code, use your own address, e.g. "localhost:6379".
func Example() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := redis.NewClient(&redis.Options{Addr: redistest.Addr(), ContextTimeoutEnabled: true})
	defer client.Close()

	switches := killswitch.MustNew(client, killswitch.Config{Key: "example:killswitch"})
	if err := switches.Load(ctx); err != nil {
		fmt.Println("starting with everything on:", err)
	}
	go switches.Run(ctx)

	checkout := switches.Middleware("checkout")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "paid")
	}))
	request := func() {
		rec := httptest.NewRecorder()
		checkout.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/checkout", nil))
		fmt.Printf("%d Retry-After=%q\n", rec.Code, rec.Header().Get("Retry-After"))
	}

	request()
	if err := switches.TurnOff(ctx, "checkout", "INC-42: double charges"); err != nil {
		panic(err)
	}
	request()
	fmt.Println(errors.Is(switches.Check("checkout"), killswitch.ErrOff)) // Outside HTTP.
	if err := switches.TurnOn(ctx, "checkout"); err != nil {
		panic(err)
	}
	request()
	// Output:
	// 200 Retry-After=""
	// 503 Retry-After="30"
	// true
	// 200 Retry-After=""
}
