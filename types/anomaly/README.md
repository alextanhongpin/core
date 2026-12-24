# anomaly

Detect unusual requests and actions in a stream, using a fixed amount of memory
however many users or actions it sees.

| Detector | Question it answers | Example | Default memory |
| --- | --- | --- | --- |
| `Burst` | Is this key far busier than usual? | A user who makes 20 requests a minute makes 500. | 64 KiB |
| `Rarity` | Is this action unusual for this actor? | A support agent exports the user table for the first time. | 1 MiB |

**Use it for:** flagging events to log, review, or challenge.

**Don't use it for:** enforcing quotas (use
[sync/ratelimit](../../sync/ratelimit/)), or outliers in a numeric value such as
latency (use [welford](../welford/)). A high score means unusual, not malicious.

## Installation

```sh
go get github.com/alextanhongpin/core/types/anomaly
```

This package is part of the `types` module; check its `go.mod` for the required Go version.

## Quick start

Create each detector once and share it between requests:

```go
burst, err := anomaly.NewBurst(anomaly.BurstConfig{Window: time.Minute})
if err != nil {
	log.Fatal(err)
}
rarity, err := anomaly.NewRarity(anomaly.RarityConfig{})
if err != nil {
	log.Fatal(err)
}

detect := func(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := userID(r) // your own lookup
		if score := burst.Add(user); score > 8 {
			slog.Warn("unusual request volume", "user", user, "score", score)
		}
		if score := rarity.Add(user, r.Pattern); score > 12 {
			slog.Warn("unusual action", "user", user, "action", r.Pattern, "score", score)
		}
		next.ServeHTTP(w, r)
	})
}
```

`r.Pattern` is set by `http.ServeMux` once it has matched a route, so wrap the
handlers you register, not the mux. Use route patterns such as
`GET /orders/{id}` as actions. Raw URLs make almost every action look new.

## Sample use cases

What you count matters more than the settings. Pick the key, or the actor and
action, to match the behavior you want to catch:

| To catch | Call | Notes |
| --- | --- | --- |
| Scraping or a leaked API key | `burst.Add(apiKeyID)` | Use the key's ID, not the secret, so it is safe to log. |
| Password guessing from one address | `failures.Add(ip)` on failed logins only | Lower `Floor` to about 3; a few typos are normal. |
| Password guessing against one account | `failures.Add(username)` on failed logins only | Also catches attempts spread over many addresses. |
| Spam: mass invites, comments, or follows | `burst.Add(userID + ":invite.send")` | Including the action gives each one its own baseline. |
| Abuse of one endpoint, such as password reset | `burst.Add(r.Pattern)` | Set `Floor` near the endpoint's normal traffic. |
| Possible account takeover | `rarity.Add(userID, country)` at login | Use a threshold around 8; logins are infrequent, so scores stay lower. |
| Staff acting outside their job | `rarity.Add(role, action)` | New staff are judged by what their colleagues do. |
| A service calling something new | `rarity.Add(serviceName, "db.users.delete")` | Services repeat themselves, so new actions stand out. |

Use a separate detector for each row, since each needs its own window, floor, or
history. The failed login, login country, and role cases are runnable in
[example_test.go](./example_test.go).

## API

```go
func NewBurst(cfg BurstConfig) (*Burst, error)
func (b *Burst) Add(key string) float64

func NewRarity(cfg RarityConfig) (*Rarity, error)
func (r *Rarity) Add(actor, action string) float64
```

| Field | Default | Meaning |
| --- | --- | --- |
| `BurstConfig.Window` | 1 minute | Period over which occurrences are counted. |
| `BurstConfig.Alpha` | 0.1 | Weight of the latest window in the baseline. |
| `BurstConfig.Floor` | 10 | Count per window treated as normal for every key. |
| `BurstConfig.Now` | `time.Now` | Clock. |
| `RarityConfig.History` | 1,000,000 | Events after which all counts are halved. |
| `Width`, `Depth` | 2048 × 4, 65536 × 4 | Sketch size, for `Burst` and `Rarity`. |

## Choosing thresholds

- **Burst** returns standard deviations above the baseline:
  `(count - baseline) / sqrt(baseline)`. This assumes evenly random arrivals.
  Real traffic is burstier, so start around 8 rather than the usual 3.
- **Rarity** returns bits of surprise, `-log2(p)`: 10 is about 1 in 1,000 and 12
  about 1 in 4,000. Start around 12.

These are starting points. Log the scores of your own traffic first and pick a
threshold that flags a number of events you can review.

## Behavior and guarantees

- `Burst` returns 0 until its first window completes. `Rarity` scores are low
  until it has enough history; an actor without history is judged by how common
  the action is among all actors.
- `Burst` scores every occurrence, so once a key passes the threshold, each
  further occurrence in that window does too. Deduplicate alerts if needed.
- Every event is learned, including anomalies. Behavior that persists becomes
  normal, and someone who ramps up slowly can avoid detection.
- `Burst` does not know about daily or weekly cycles.
- Counts are approximate. Collisions between keys can only overestimate them,
  which can hide an anomaly or, less often, raise a false one. Size `Width` for
  your traffic, assuming depth 4:
  - `Burst`: a count is too high by more than `2.7 × events per window / Width`
    with probability below 2%.
  - `Rarity`: use at least 3 times the number of distinct actors, actions, and
    actor-action pairs to miss under 1% of unusual actions. The default suits
    about 20,000, such as 4,000 users with 4 actions each. If it is too small,
    many are missed without any error.
- State is held in memory, per process, and lost on restart. Behind a load
  balancer, each replica sees only its share of the traffic.
- Both detectors are safe for concurrent use.

## Testing

```sh
go vet ./anomaly/
go test -race -count=1 ./anomaly/
```

Run from the `types` directory.
