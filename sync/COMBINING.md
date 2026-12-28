# Combining packages

How to nest the `sync` and [`dsync`](../dsync/) packages around one operation.
The order matters: a wrong order can multiply load or open a circuit breaker
for a healthy dependency.

## Calling a dependency

Outermost first:

> overall deadline → retry → throttle → rate limit → circuit breaker → attempt timeout → call

| Order | Otherwise |
| --- | --- |
| Retry outside throttle | A permit is held during backoff, so callers are rejected while the dependency is idle. |
| Throttle outside rate limit | Tokens are spent on calls that the throttle then rejects. |
| Rate limit outside breaker | Local denials count as failures and open the breaker. |
| Retry outside breaker | The breaker sees one failure per retry loop instead of one per call, so it opens later. |
| Breaker outside attempt timeout | The breaker does not see timeouts. |

Retry in one layer only. Three nested layers of three retries can make 64 calls
for one request.

### HTTP

```go
breaker := circuitbreaker.MustNew(circuitbreaker.Config{
	FailureThreshold: 20,
	FailurePeriod:    10 * time.Second,
	OpenTimeout:      5 * time.Second,
})
retrier, err := retry.New(retry.Config{
	MaxRetries: 3,
	Backoff:    backoff.NewExponential(50*time.Millisecond, 2*time.Second),
	Retryable:  retry.NonRetryableErrors(circuitbreaker.ErrOpened),
})
if err != nil {
	return err
}
transport := http.DefaultTransport.(*http.Transport).Clone()
transport.ResponseHeaderTimeout = time.Second // per attempt

client := &http.Client{
	Timeout: 10 * time.Second, // all attempts and waits
	Transport: retry.NewRoundTripper(
		// Without WithFailedResponse, retry cannot see Retry-After.
		circuitbreaker.NewTransporter(transport, breaker, circuitbreaker.WithFailedResponse()),
		retrier,
		retry.WithRetryAfter(5*time.Second),
	),
}
```

### Functions

```go
call := retry.Func(
	throttle.Func(
		ratelimit.Func(
			circuitbreaker.Func(getUserWithTimeout, breaker),
			ratelimit.FuncConfig[string]{RateLimiter: limiter, KeyFn: keyFn},
		),
		throttler,
	),
	retrier,
)
user, err := call(ctx, "42")
```

## What not to retry

Retry repeats every error except cancellation and deadlines unless you say
otherwise. These errors mean that trying again soon is useless or harmful, and
each retry spends the shared retry budget:

```go
Retryable: retry.NonRetryableErrors(
	circuitbreaker.ErrOpened,      // the breaker is protecting the dependency
	throttle.ErrCapacityExceeded,  // this process is overloaded
	throttle.ErrTimeout,
	ratelimit.ErrTooManyRequests,  // wait for RetryAfter instead
)
```

Add the `dsync` errors you use. They are different values from the `sync` ones:
`circuitbreaker.ErrOpened`, `idempotent.ErrRequestMismatch`,
`idempotent.ErrLockConflict` (the work ran, but its result was not stored) and
`singleflight.ErrTimeout`. `lock.ErrLocked` can also mean that the lock was lost
while your function was running; `dsync/lock` has its own retry for acquiring it.

`NonRetryableErrors` retries an attempt that hit its own timeout. The attempt may
still have taken effect, so add `context.DeadlineExceeded` if the operation is
not safe to repeat.

## Handling a request or message

> rate limit → throttle → idempotent → lock → work

- Rate limit and throttle first, so that rejected requests cost nothing.
- `idempotent` outside `lock`, so that replays do not queue for the lock.
- Retries go inside, around single calls to dependencies. Retrying around
  `idempotent` runs the whole handler again, including side effects that already
  happened. Send an idempotency key downstream too.

## Filling a cache

> cache → throttle → retry (few) → breaker → load

- Throttle the load function, not the cache, so that hits are never blocked.
- Retry inside the load function. Outside it, every waiting caller retries.
- For `dsync/singleflight`, set `WaitTTL` above the total time of a load with its
  retries, or waiters time out while the load succeeds.

## Staying recoverable after an overload

An overloaded service can stay overloaded after the cause is gone, because
retries, cache misses or queues of abandoned calls keep it busy (a *metastable
failure*). The defaults cannot prevent this on their own, because they do not
know your capacity:

- **Set `throttle.Config.Limit`** to what the resource can handle. Keep
  `(Limit + BacklogLimit) / throughput` below your clients' timeout.
- **Keep the retry budget on.** It is on by default; `retry.NewNoopThrottler`
  turns it off. Share one `retry.Throttler` per dependency.
- **Limit concurrent cache loads** if many keys can miss at once.
- **Lower the breaker's `OpenTimeout`** (default 1 minute) if a dependency
  usually recovers faster, and limit probes with `HalfOpenMaxCalls`.
- **Set Redis client timeouts.** go-redis ignores context deadlines while reading
  unless `ContextTimeoutEnabled` is set. Most `dsync` calls return an error
  when Redis is down; decide for each use whether to go on without them. The
  `ratelimit` middleware asks you for that choice (`OnFailure`), and
  `killswitch` keeps its last known state.
