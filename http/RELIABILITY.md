# Building reliable HTTP servers

How to put the packages in this repo together so that one HTTP service survives
slow dependencies, retries, overload, a Redis outage and deploys. For calls
between components inside a request, see [Combining packages](../sync/COMBINING.md).

- [A complete server](#a-complete-server)
- [Middleware order](#middleware-order)
- [Timeouts](#timeouts)
- [When Redis is down](#when-redis-is-down)
- [Overload](#overload)
- [Shutdown and deploys](#shutdown-and-deploys)
- [Rollout checklist](#rollout-checklist)
- [What this does not protect against](#what-this-does-not-protect-against)

## A complete server

A JSON API behind a load balancer, with Redis and one outgoing dependency. It
needs Go 1.27 and Redis 8.4 (for [`idempotent`](../dsync/idempotent/)). The
limits are examples: replace them with your own numbers.

```go
package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"time"

	"github.com/alextanhongpin/core/dsync/idempotent"
	"github.com/alextanhongpin/core/dsync/killswitch"
	"github.com/alextanhongpin/core/dsync/ratelimit"
	"github.com/alextanhongpin/core/http/auth"
	"github.com/alextanhongpin/core/http/chain"
	"github.com/alextanhongpin/core/http/clientip"
	"github.com/alextanhongpin/core/http/health"
	"github.com/alextanhongpin/core/http/middleware"
	"github.com/alextanhongpin/core/http/requestid"
	"github.com/alextanhongpin/core/http/server"
	"github.com/alextanhongpin/core/metrics"
	"github.com/alextanhongpin/core/sync/backoff"
	"github.com/alextanhongpin/core/sync/circuitbreaker"
	localratelimit "github.com/alextanhongpin/core/sync/ratelimit"
	"github.com/alextanhongpin/core/sync/retry"
	"github.com/alextanhongpin/core/sync/throttle"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

const (
	version  = "1.0.0"
	replicas = 4 // how many copies of this service run

	providerTimeout = 8 * time.Second  // one outgoing call with all its retries
	handlerTimeout  = 10 * time.Second // the client gets a 503 after this
	writeTimeout    = 15 * time.Second // responses written after this are lost
	shutdownTimeout = 20 * time.Second // below the orchestrator's grace period
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logger := slog.New(contextLogger{slog.NewJSONHandler(os.Stderr, nil)})
	slog.SetDefault(logger)

	// Shared state. Nothing here is fatal: the service must also start while
	// Redis is down.
	rdb := redis.NewClient(&redis.Options{
		Addr:                  cmp.Or(os.Getenv("REDIS_ADDR"), "localhost:6379"),
		ContextTimeoutEnabled: true, // without it, middleware timeouts are ignored
		DialTimeout:           time.Second,
		ReadTimeout:           500 * time.Millisecond,
		WriteTimeout:          500 * time.Millisecond,
		MaxRetries:            1,
	})
	defer rdb.Close()
	go every(ctx, time.Minute, func() {
		// Repeated, because Redis can lose the functions along with its data.
		if err := ratelimit.Setup(ctx, rdb); err != nil {
			logger.Error("rate limit setup", "err", err)
		}
	})
	switches := killswitch.MustNew(rdb, killswitch.Config{Key: "killswitch:shop"})
	if err := switches.Load(ctx); err != nil {
		logger.Error("starting with everything switched on", "err", err)
	}
	go switches.Run(ctx)

	provider, err := newProviderClient()
	if err != nil {
		return err
	}

	// Middleware for single routes.
	measure := func(h http.Handler) http.Handler { return metrics.RequestDurationHandler(version, h) }
	authenticate := func(h http.Handler) http.Handler {
		return auth.BearerHandlerWithConfig(h, auth.BearerAuthConfig{Secret: []byte(os.Getenv("JWT_SECRET"))})
	}
	ipLimit := rateLimit(ctx, rdb, "ip", ratelimit.Config{Limit: 600, Period: time.Minute, Burst: 99}, ipKey)
	userLimit := rateLimit(ctx, rdb, "user", ratelimit.Config{Limit: 120, Period: time.Minute, Burst: 19}, userID)
	deadline := func(h http.Handler) http.Handler { return http.TimeoutHandler(h, handlerTimeout, "timeout") }
	shedder := throttle.MustNewShedder(throttle.ShedderConfig{Limit: 200}) // measure your own
	shed := func(p throttle.Priority) chain.Middleware {
		return func(h http.Handler) http.Handler {
			return throttle.ShedHTTP(h, shedder, func(*http.Request) throttle.Priority { return p })
		}
	}
	once := idempotent.MustNewMiddleware(idempotent.MiddlewareConfig{
		Idempotent: idempotent.MustNewWithRedis(rdb),
		Scope:      userID, // add the service name if several share this Redis
		LockTTL:    handlerTimeout + 5*time.Second,
		OnError: func(r *http.Request, err error) {
			logger.ErrorContext(r.Context(), "idempotency", "err", err)
		},
	})

	// Routes, outermost middleware first.
	streams := make(chan struct{}) // closed when the shutdown starts
	mux := http.NewServeMux()
	mux.Handle("GET /orders", chain.Handler(http.HandlerFunc(listOrders),
		measure, ipLimit, authenticate, userLimit, deadline, shed(throttle.Normal)))
	mux.Handle("POST /payments", chain.Handler(createPayment(provider, os.Getenv("PROVIDER_URL")),
		measure, ipLimit, authenticate, userLimit, switches.Middleware("payments"), deadline, shed(throttle.Critical), once))
	mux.Handle("GET /events", chain.Handler(events(streams), // no deadline, no shedder: it never ends
		measure, ipLimit, authenticate, userLimit))

	// Middleware for all routes, outermost first.
	api := chain.Handler(mux,
		middleware.MustNewSecurityHeaders(middleware.SecurityHeadersConfig{}),
		func(h http.Handler) http.Handler { return requestid.Handler(h, "X-Request-Id", uuid.NewString) },
		clientip.MustNew(clientip.Config{
			TrustedProxies: []netip.Prefix{netip.MustParsePrefix(cmp.Or(os.Getenv("LB_CIDR"), "10.0.0.0/24"))},
		}),
		middleware.Logger(logger),
		middleware.Recovery(logger),
		func(h http.Handler) http.Handler { return http.MaxBytesHandler(h, 1<<20) },
	)

	// Health checks and metrics get a private port, without any limits.
	checks := health.New(version)
	checks.AddCheck("redis", func() health.Check {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if err := rdb.Ping(ctx).Err(); err != nil {
			logger.Error("redis health check", "err", err) // not in the response: it can name hosts
			// Not unhealthy: that would take every replica out at the same time.
			return health.Check{Status: health.StatusDegraded, Message: "Redis ping failed"}
		}
		return health.Check{Status: health.StatusHealthy}
	})
	reg := prometheus.NewRegistry()
	reg.MustRegister(metrics.InFlightGauge, metrics.RequestDuration, metrics.ResponseSize, limitDecisions)
	admin := http.NewServeMux()
	admin.HandleFunc("GET /livez", checks.Live)
	admin.HandleFunc("GET /readyz", checks.Ready)
	admin.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))

	cfg := server.Config{
		WriteTimeout:    writeTimeout,
		IdleTimeout:     75 * time.Second, // above the load balancer's 60s
		ShutdownTimeout: shutdownTimeout,
	}
	apiServer := cfg.New(cmp.Or(os.Getenv("API_ADDR"), ":8080"), api)
	apiServer.RegisterOnShutdown(func() { close(streams) })
	return cfg.WaitGroup(apiServer, cfg.New(cmp.Or(os.Getenv("ADMIN_ADDR"), ":9090"), admin))
}

// Handlers

func listOrders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"data":[]}`)
}

func createPayment(client *http.Client, url string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cents int64 `json:"cents"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Cents <= 0 {
			http.Error(w, "invalid payment", http.StatusBadRequest)
			return
		}
		user, err := userID(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, _ := json.Marshal(in)
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		// The handler can run twice, so the provider needs the key too. Keys are
		// only unique per user.
		req.Header.Set("Idempotency-Key", user+":"+r.Header.Get("Idempotency-Key"))
		resp, err := client.Do(req)
		if err != nil {
			slog.ErrorContext(r.Context(), "payment provider", "err", err)
			http.Error(w, "payment provider unavailable", http.StatusBadGateway) // 5xx is not stored
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			http.Error(w, "payment provider failed", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"status":"paid"}`)
	}
}

func events(stop <-chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		rc := http.NewResponseController(w)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-stop:
				return
			case t := <-tick.C:
				// Replaces WriteTimeout, but still drops clients that stop reading.
				rc.SetWriteDeadline(t.Add(writeTimeout))
				fmt.Fprintf(w, "data: %s\n\n", t.Format(time.RFC3339))
				if err := rc.Flush(); err != nil {
					return
				}
			}
		}
	}
}

// newProviderClient returns one client per dependency: breaker and retry
// budget are shared by all calls.
func newProviderClient() (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 2 * time.Second // per attempt
	breaker := circuitbreaker.MustNew(circuitbreaker.Config{
		FailureThreshold: 20, FailurePeriod: 10 * time.Second, OpenTimeout: 5 * time.Second,
	})
	retrier, err := retry.New(retry.Config{
		MaxRetries: 2,
		Backoff:    backoff.NewExponential(50*time.Millisecond, time.Second),
		Retryable:  retry.NonRetryableErrors(circuitbreaker.ErrOpened),
	})
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Timeout: providerTimeout,
		Transport: retry.NewRoundTripper(
			circuitbreaker.NewTransporter(transport, breaker, circuitbreaker.WithFailedResponse()),
			retrier,
			retry.WithRetryAfter(2*time.Second),
			// POST is not retried by default. This one carries an idempotency key.
			retry.WithRetryableRequest(func(r *http.Request) bool { return r.Header.Get("Idempotency-Key") != "" }),
		),
	}, nil
}

// Rate limiting

var limitDecisions = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "rate_limit_decisions_total",
}, []string{"limit", "allow", "fallback"})

func rateLimit(ctx context.Context, rdb *redis.Client, name string, cfg ratelimit.Config, key func(*http.Request) (string, error)) chain.Middleware {
	// Used while Redis is down: this replica's share of the limit.
	local := localratelimit.MustNewGCRA(localratelimit.Config{
		Limit: max(cfg.Limit/replicas, 1), Period: cfg.Period, Burst: cfg.Burst / replicas,
	})
	go every(ctx, cfg.Period, local.Clear) // or it keeps every key it has seen
	return ratelimit.MustNewMiddleware(ratelimit.MiddlewareConfig{
		Limiter: ratelimit.MustNewGCRA(rdb, cfg),
		KeyFunc: func(r *http.Request) (string, error) {
			k, err := key(r)
			return "rl:shop:" + name + ":" + k, err
		},
		OnFailure: ratelimit.FailLocal,
		Fallback: func(key string) (bool, time.Duration) {
			res := local.Limit(key)
			return res.Allow, res.RetryAfter
		},
		DryRun: os.Getenv("RATE_LIMIT_DRY_RUN") == "true",
		Observe: func(_ context.Context, d ratelimit.Decision) {
			limitDecisions.WithLabelValues(name, strconv.FormatBool(d.Allow), strconv.FormatBool(d.Fallback)).Inc()
		},
	})
}

func ipKey(r *http.Request) (string, error) {
	addr, ok := clientip.FromContext(r.Context())
	if !ok {
		return "", errors.New("no client IP")
	}
	return clientip.RateLimitKey(addr), nil
}

func userID(r *http.Request) (string, error) {
	claims, ok := auth.ClaimsContext.Value(r.Context())
	if !ok || claims.Subject == "" {
		return "", errors.New("not authenticated")
	}
	return claims.Subject, nil
}

// Helpers

// contextLogger adds the request ID and client IP to every log line.
type contextLogger struct{ slog.Handler }

func (h contextLogger) Handle(ctx context.Context, rec slog.Record) error {
	if id, ok := requestid.Context.Value(ctx); ok {
		rec.AddAttrs(slog.String("request_id", id))
	}
	if ip, ok := clientip.FromContext(ctx); ok {
		rec.AddAttrs(slog.String("client_ip", ip.String()))
	}
	return h.Handler.Handle(ctx, rec)
}

// every runs fn now and then once per period, until ctx is done.
func every(ctx context.Context, period time.Duration, fn func()) {
	for ctx.Err() == nil {
		fn()
		select {
		case <-ctx.Done():
		case <-time.After(period):
		}
	}
}
```

```sh
REDIS_ADDR=localhost:6379 JWT_SECRET=... PROVIDER_URL=https://... LB_CIDR=10.0.0.0/24 ./shop
```

Point the load balancer's health check at `:9090/readyz`, and keep that port off
the internet: it exposes metrics and error messages.

## Middleware order

[`chain.Handler`](./chain/) takes the outermost middleware first. For all routes:

> security headers → request ID → client IP → logger → recovery → body limit → mux

And for each route, inside the mux:

> metrics → IP limit → auth → user limit → kill switch → deadline → shedder → idempotency → handler

| Middleware | Place it | Otherwise |
| --- | --- | --- |
| Security headers, CORS | Outside everything that can reject | A 401, 429 or 503 lacks the headers. With CORS inside auth, preflight requests get a 401, because browsers send them without credentials. |
| [Request ID](./requestid/), [client IP](./clientip/) | Outside the logger and anything that reads them | They are stored in the request context, which only inner handlers see. An IP limit outside `clientip` has no key and answers 500. |
| Logger | Outside recovery | A panic skips the log line, so the request that crashed is missing from the access log. |
| Recovery | Outside [ETag and cache](./httpcache/) | A panic after the first write becomes a 200 with a broken body and an ETag. |
| [Metrics](../metrics/) | Per route, or directly around the mux | Middleware in between that adds a context value copies the request, so the `path` label is empty. The same goes for span names from [`telemetry.HTTPHandler`](../telemetry/). |
| IP limit | Outside auth | Guessing tokens is not limited. |
| User limit | Inside auth | There is no user yet, so the key function fails and every request gets a 500. |
| Kill switch | Outside deadline, shedder, idempotency and cache | It costs nothing, so check it early. Outside it, a response cache keeps serving hits while the route is off. |
| Deadline (`http.TimeoutHandler`) | Outside shedder and idempotency | See below. |
| Shedder or [throttle](../sync/throttle/) | Inside the rate limits | Clients that are over their limit take slots from the others. |
| [Idempotency](../dsync/idempotent/) | Inside auth and rate limits | Its scope is the user: without one, every request gets a 500. Outside the limits, rejected requests still cost memory and Redis writes. |
| `httpcache.NewCache` | Public routes only; inside auth if you must | It bypasses requests with `Authorization` or `Cookie`, but knows no other credentials. Outside auth with an `X-Api-Key` header, it serves one client's response to anyone. |
| `httpcache.NewETag` | Outside the cache | Cache hits never become a 304. Either side of auth is safe: the handler always runs. |

`auth.BearerHandler` lets requests **without** a token through. Use
`BearerHandlerWithConfig`, as above, or add `RequireBearerHandler`.

With browsers, add `Idempotency-Key` to `CORSConfig.AllowedHeaders`; it is not in
the default list. `CORS` cannot expose response headers, so scripts on another
origin cannot read `Retry-After`.

### The deadline and what is inside it

`http.TimeoutHandler` answers 503 when the time is up and **does not wait for the
handler**, which keeps running until it notices that its context has ended.

| | Deadline outside (right) | Deadline inside (wrong) |
| --- | --- | --- |
| Idempotency | The 503 is never stored. While the handler runs, a retry gets 409. If the handler still finishes, its response is stored and replayed. | Idempotency sees the 503 and releases the key. A retry runs the handler again **while the first one is still running**. |
| Shedder, throttle | The slot is held until the handler really returns. | The slot is free too early, so more handlers run than the limit allows. |

- The deadline reaches the handler through idempotency, but a client disconnect
  does not. A payment is not cut off because someone closed a tab.
- Pass `r.Context()` to every call. A handler that ignores it keeps running after
  the 503.
- A handler that panics after the 503 is not logged by any outer middleware.
- `TimeoutHandler` buffers the response and does not support flushing, so
  streaming does not work through it. Idempotency does not support it either.

## Timeouts

Each value must fit inside the next one:

| Value in the example | Time | Otherwise |
| --- | --- | --- |
| `ResponseHeaderTimeout`, one attempt | 2s | One slow attempt uses up the time for the retries. |
| `http.Client.Timeout`, all attempts | 8s | The deadline ends the call first, and the handler cannot report what failed. |
| `http.TimeoutHandler` | 10s | The client gets an empty reply instead of a 503, because the response is written after `WriteTimeout`. |
| `WriteTimeout` | 15s | A response in progress at shutdown is cut off. |
| `ShutdownTimeout` | 20s | The orchestrator kills the process while it drains. |
| Orchestrator grace period, for example Kubernetes | 30s | |

These have their own rules:

| Value | Rule | Otherwise |
| --- | --- | --- |
| `IdleTimeout` | Longer than the load balancer's idle timeout (60s by default on an AWS ALB) | The load balancer reuses a connection that the server is just closing, and clients see random 502s. The default is `ReadTimeout`, 5s. |
| Load balancer and client timeouts | Longer than the handler deadline | They give up and retry while the first request is still running. |
| `LockTTL` | Longer than the handler deadline | The lease is renewed while the handler runs, but in a Redis outage it can expire before the handler ends, and a retry can overlap. After a crash, the key is blocked for up to this long. |
| `KeepTTL` | Longer than clients keep retrying | A late retry runs the handler again. |
| `redis.Options.ReadTimeout` | Well below the handler deadline | It bounds Redis calls without a deadline of their own, once per attempt (`MaxRetries` + 1). The default is 3s. |
| `ContextTimeoutEnabled` | `true` | go-redis ignores context deadlines while it waits for a reply, so the 50ms limit of the rate limiter has no effect. |

**`WriteTimeout` does not stop a handler.** The context is not canceled and the
handler does not notice: its work is done, but the response is lost. Only a
context deadline stops work.

**`BaseContext` cannot set a deadline per request.** `net/http` calls it once per
listener, when the server starts, so a deadline there ends all requests after
that moment. `ConnContext` runs once per connection, which serves many requests.
A deadline per request needs a middleware such as `http.TimeoutHandler`.
Setting `BaseContext` also stops [`server`](./server/) from canceling requests
that outlive the shutdown.

**Streams** need `WriteTimeout` replaced, not removed. The example moves the write
deadline with every event, which also drops clients that no longer read. Send
something more often than `WriteTimeout` and the load balancer's idle timeout.

## When Redis is down

| Uses Redis | Behavior | What to choose |
| --- | --- | --- |
| [Rate limit](../dsync/ratelimit/) | `OnFailure` decides. Each check waits up to 50ms; after 5 failures in a row, Redis is skipped for a second at a time. | `FailLocal` for most APIs. `FailClosed` if a call costs money. `FailOpen` only if the limit is a courtesy. |
| [Kill switch](../dsync/killswitch/) | The last known state stays. A process that **starts** during the outage has everything on. | Nothing to choose. If a switch must hold, do not restart during the outage. |
| Idempotency, before the handler | 503, the handler does not run. | Nothing to choose: running anyway could charge twice. |
| Idempotency, after the handler | The response is sent after up to 5s of retries. If it was not stored, `OnError` gets `ErrResponseNotStored` and a later retry can run the handler again. | Pass the key on to the provider, as the example does, or use a unique constraint. |
| Response cache in Redis | Every request is a miss, after at most `CacheConfig.Timeout`. | Limit the work behind it with a shedder. |

So in the example, `GET /orders` keeps working with local limits, and
`POST /payments` answers 503 until Redis is back.

- **Do not make Redis a condition for starting or for readiness.** All replicas
  would restart or leave the load balancer at the same time. Report it as
  `StatusDegraded`, which is still a 200.
- **Lost functions look like an outage.** If Redis restarts empty, every check
  fails with `ratelimit.ErrNotSetup` until `Setup` runs again. That is why the
  example repeats it.
- **Do not let Redis evict keys.** Eviction removes idempotency keys and kill
  switches. Use `maxmemory-policy noeviction`, and another Redis for caches.

## Overload

| Limit | Protects against | Client sees |
| --- | --- | --- |
| Rate limit per IP or user | One client taking everything | 429 with `Retry-After` |
| Shedder or throttle | More concurrent work than one process can do, whoever sends it | 503 with `Retry-After: 1` |
| `http.MaxBytesHandler` | Large bodies filling memory | An error while reading the body: answer 413 or 400 |
| Handler deadline | Work that nobody waits for anymore | 503 |
| Circuit breaker, client timeout | A slow dependency holding all your handlers | Your own error, for example 502 |

- **Choose the shedder's limit from a load test.** Requests in progress are
  roughly requests per second × latency: 500 per second at 100ms is 50. Too high,
  and the process is overloaded before anything is rejected.
- **Choose priorities by route or user,** never by a header that anyone can set.
- **Leave streams out of the shedder,** because each one holds a slot for as long
  as it is open. To limit the number of streams, give them a throttle of their own.
- **Set a smaller body limit than the default.** `request.DecodeJSON` reads up to
  10 MiB and idempotency 1 MiB per request.
- **Limits only help if clients back off.** A rejected request is cheap, but not
  free. Clients should honor `Retry-After`, wait longer each time and stop after a
  few attempts; [`sync/retry`](../sync/retry/) does so with `WithRetryAfter`. It
  retries 503 by default, but not 429.
- **Retry in one layer.** The retries here multiply those of your callers. The
  retry budget and the breaker of the example stop retries when most calls fail,
  but only if all calls to that dependency share one client.

## Shutdown and deploys

On SIGTERM, `server.Config.WaitGroup`:

1. closes the listeners **at once**, on all servers. New connections are refused;
2. waits up to `ShutdownTimeout` for requests in progress;
3. cancels the contexts of what is left and returns, whether or not they finished.

Three things need your attention:

- **The load balancer does not know yet.** Until it notices, it sends requests to
  a closed port. `server` has no delay before it closes the listeners, and
  `health` has no draining state. On Kubernetes, add a `preStop` hook that sleeps
  for 5 to 10 seconds. The grace period includes that sleep, so
  `preStop` + `ShutdownTimeout` must stay below it.
- **Open streams block the shutdown** for the whole `ShutdownTimeout`, because
  their contexts stay valid. Tell them to stop with `RegisterOnShutdown`, as the
  example does.
- **Shutdown does not wait for handlers that have lost their client.** After a
  timeout or a disconnect, `TimeoutHandler` has already returned while the handler
  may still run. The process can exit in the middle of a payment. The key is then
  blocked until `LockTTL` has passed, and a retry runs the handler again. This is
  another reason to pass the key on.

If your load balancer depends on health checks to notice a shutdown, fail
readiness first and keep serving for a while. Replace `cfg.WaitGroup` with:

```go
// serve replaces cfg.WaitGroup(api, admin).
func serve(checks *health.Handler, api, admin *http.Server) error {
	var draining atomic.Bool
	checks.AddCheck("draining", func() health.Check {
		if draining.Load() {
			return health.Check{Status: health.StatusUnhealthy, Message: "shutting down"}
		}
		return health.Check{Status: health.StatusHealthy}
	})

	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	failed := make(chan error, 2)
	go func() { failed <- api.ListenAndServe() }()
	go func() { failed <- admin.ListenAndServe() }()
	select {
	case err := <-failed:
		return err
	case <-stop.Done():
	}

	draining.Store(true)         // /readyz answers 503, everything else still works
	time.Sleep(10 * time.Second) // until the load balancer has noticed
	ctx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	err := api.Shutdown(ctx) // first, so that health checks and metrics keep working
	return errors.Join(err, admin.Shutdown(ctx))
}
```

Make the sleep longer than the health check interval × the number of failures
that the load balancer needs, and add it to the grace period.

**Liveness must not check dependencies.** `Live` does not. If it failed with the
database, the orchestrator would restart every replica, which does not repair the
database.

## Rollout checklist

1. Set the server, client and Redis timeouts first. They need no tuning by traffic.
2. Check `client_ip` in the logs. If it is the load balancer's address, fix
   `TrustedProxies` before you limit by IP, or all clients share one limit.
3. Turn on rate limits with `DryRun`. Look at who would be rejected for at least
   one full traffic cycle, then enforce. Dry run applies to `ratelimit` only.
4. Run a load test past the shedder's limit. Latency of accepted requests should
   stay flat while 503s go up.
5. Stop Redis in staging, then start the service without it.
6. Send the same payment twice, also in parallel, and with another body.
7. Turn a route off and on with the kill switch, so that people know how.
8. Deploy under load and count failed requests. The goal is zero.

Watch:

| Metric | Means |
| --- | --- |
| `request_duration_seconds` by `path` and `status` | Latency and errors. 503 can be the shedder, a kill switch, the deadline, Redis under idempotency, or a client that disconnected. |
| `in_flight_requests` | How close you are to the shedder's limit. It includes streams. |
| `rate_limit_decisions_total{allow="false"}` | Rejected clients, or those that a dry run would reject. |
| `rate_limit_decisions_total{fallback="true"}` | Redis is failing for the rate limiter. |
| `idempotent.ErrResponseNotStored` in `OnError` | A request that may run twice. Alert on it. |
| `ShedderConfig.OnReject` | Rejections by priority. `Critical` should be zero. |

## What this does not protect against

- **DDoS.** Every limit here runs after the connection was accepted and the
  headers were read. Large floods need your cloud provider, CDN or load balancer.
- **Many different clients.** A limit per IP or user does not limit the total.
  Only the shedder does, and it rejects good and bad requests alike.
- **Clients that bypass the load balancer.** Whoever can connect from a trusted
  address can choose their IP. Close that path in the network.
- **Handlers that ignore their context,** such as a long computation. No timeout
  here can stop them.
- **Exactly-once execution.** Idempotency makes duplicates rare, not impossible;
  see [when the handler can still run twice](../dsync/idempotent/README.md#when-the-handler-can-still-run-twice).
- **Hijacked connections** such as WebSockets. Shutdown neither waits for them
  nor closes them.
- **Losing data in Redis.** Limits reset, idempotency keys are gone and everything
  that was switched off is on again.
