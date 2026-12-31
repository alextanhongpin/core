# core

[![Go Reference](https://pkg.go.dev/badge/github.com/alextanhongpin/core.svg)](https://pkg.go.dev/github.com/alextanhongpin/core)

Go packages for HTTP services, concurrency control, Redis coordination, and typed utilities.

## Installation and documentation

Install the package you need. Modules are released independently, so check the
selected module's `go.mod` for its required Go version.

The root `core` package is a documentation overview with links to the modules.
Install individual modules to use their APIs; installing the root does not install
the libraries. Root release tags version the overview, while each module's tags
version its own API and documentation.

```sh
go get github.com/alextanhongpin/core/sync/throttle
go doc github.com/alextanhongpin/core/sync/throttle
```

Browse the [Go package reference](https://pkg.go.dev/github.com/alextanhongpin/core)
and the package READMEs below for examples, defaults, errors, and lifecycle rules.

## Claude Code skills

This repository is also a Claude Code plugin marketplace for the agent skills in
alextanhongpin's repositories. Each skill stays in the repository whose code it
describes; `.claude-plugin/marketplace.json` points at them, so they are installed
from one place.

```sh
claude plugin marketplace add alextanhongpin/core
claude plugin install dbtx@alextanhongpin
claude plugin install webmcp@alextanhongpin
claude plugin install go-postgres-template@alextanhongpin
```

| Plugin | Skills | Source |
| --- | --- | --- |
| `dbtx` | `dbtx-integrate`, `dbtx-postgres-patterns` | [dbtx](https://github.com/alextanhongpin/dbtx) `skills/` |
| `webmcp` | `webmcp` | [js-webmcp](https://github.com/alextanhongpin/js-webmcp) `plugins/webmcp/` |
| `go-postgres-template` | `add-api`, `go-clean-architecture` | [go-postgres-template](https://github.com/alextanhongpin/go-postgres-template) `.claude/skills/` |

Run `claude plugin marketplace update alextanhongpin` to pick up skill changes.
To add a repository's skills, add an entry to `plugins` and run
`claude plugin validate .`.

## Quick start: limit concurrent work

Use a throttle to protect a downstream service or connection pool. This program
admits an operation through a limiter; concurrent callers share the same instance.

```go
package main

import (
	"context"
	"log"

	"github.com/alextanhongpin/core/sync/throttle"
)

func main() {
	limiter, err := throttle.New(throttle.Config{Limit: 8})
	if err != nil {
		log.Fatal(err)
	}
	err = limiter.Do(context.Background(), func(ctx context.Context) error {
		log.Println("work admitted")
		return nil
	})
	if err != nil {
		log.Print(err)
	}
}
```

## Choose a package

| Scenario | Package |
| --- | --- |
| Bound concurrent calls and optional backlog | [sync/throttle](sync/throttle/) |
| Calculate delays for retries, polling, or reconnects | [sync/backoff](sync/backoff/) |
| Retry transient failures with backoff | [sync/retry](sync/retry/) |
| Batch key lookups and share in-flight results | [sync/dataloader](sync/dataloader/) |
| Protect a failing dependency | [sync/circuitbreaker](sync/circuitbreaker/) |
| Enforce per-key quotas within one process | [sync/ratelimit](sync/ratelimit/) |
| Coordinate replicas using Redis | [dsync](dsync/) |
| Flag unusual request volumes or user actions in fixed memory | [types/anomaly](types/anomaly/) |
| Transform, filter, or group slices | [types/list](types/list/) |
| Load settings from a YAML file per environment and environment variables | [config](config/) |
| Encrypt data so it stays safe against quantum computers | [crypto/pqc](crypto/pqc/) |
| Let users log in with passkeys | [security/passkey](security/passkey/) |
| Hash, verify, and set requirements for passwords | [security/password](security/password/) |
| Ask for an authenticator app code as a second factor | [security/totp](security/totp/) |
| Issue API keys, session tokens, or reset links | [security/token](security/token/) |
| Fetch a URL that a user supplied, without exposing your network | [media](media/) (`media.NewClient`) |
| Fetch, validate, and standardize images, audio, and documents | [media](media/) |

## Errors and pitfalls

Handle constructor errors before using an instance. `Must` constructors panic on
invalid inputs and are intended for startup wiring. Use `errors.Is` for documented
sentinel errors, since an operation may wrap or join them with backend errors.

In-memory limiters apply to one process. Redis coordination requires a compatible
Redis server and caller-owned client cleanup; circuit breakers and rate limiters
also require `Setup`. Lease-based coordination can allow overlapping work after
expiry or failover. Consult the chosen package's README for these requirements.

Callbacks must honor cancellation. Stop background workers and close owned file
handles when their lifetime ends. Configure retry policies around operations that
are safe to repeat.

---

## Packages Overview

### sync
- **[backoff](sync/backoff/)**, **[retry](sync/retry/)**: Delays, and retries with a shared budget.
- **[throttle](sync/throttle/)**, **[circuitbreaker](sync/circuitbreaker/)**: Bound concurrent calls, and stop calling a failing dependency.
- **[cache](sync/cache/)**, **[dataloader](sync/dataloader/)**, **[promise](sync/promise/)**: Share values, batch lookups, and in-flight results.
- **[lock](sync/lock/)**, **[flock](sync/flock/)**: Locks per key, and files generated by one process at a time.
- **[goroutine](sync/goroutine/)**, **[pipeline](sync/pipeline/)**, **[broadcast](sync/broadcast/)**: Background work, channel stages, and delivery to many subscribers.
- **[snapshot](sync/snapshot/)**: Fire a policy after enough changes and time.

### sync/ratelimit
- **GCRA and FixedWindow**: Concurrent per-key admission with allowance and retry metadata.
- **Adapters**: Function decorators and HTTP middleware for enforcing quotas.

### dsync/singleflight
- Coalesce local calls and coordinate cross-process cache fills with Redis leases.

### dsync/lock
- Token-checked Redis leases with optional renewal.

### dsync/cache
- Typed Redis and FS storage with pluggable codecs; use dsync/singleflight for cross-process fills.

### dsync/ratelimit, dsync/circuitbreaker
- Quotas and circuit breakers shared by all replicas through Redis Functions.

### dsync/idempotent
- Return the stored result when a client repeats a request.

### dsync/killswitch
- Turn features or routes off on every replica.

### dsync/channel
- Broadcast streams in which every reader keeps its own position.

### http
- **auth**: Basic, Bearer, and JWT middleware.
- **chain**: Middleware composition.
- **clientip**: Client IP behind trusted proxies.
- **contextkey**: Collision-free typed context keys (`contextkey.New[T](name)`).
- **handler**: Base controller helpers.
- **health**: Liveness and readiness checks.
- **httpcache**: `ETag` responses, and a response cache that skips the handler.
- **middleware**: CORS, security headers, recovery, and logging (rate limiting lives in [sync/ratelimit](sync/ratelimit/)).
- **pagination**: Cursor and offset pagination.
- **request** / **response**: Bounded body decoding, binding, validation, and JSON responses.
- **requestid**: Validated request ID propagation.
- **server**: `net/http` servers with timeouts and graceful shutdown.
- **templ**: html/template rendering with optional hot reload.
- **webhook**: HMAC-SHA256 request signing and verification with key rotation and replay windows.

### ab
- A/B rollouts, fixed-split conversion tests, weighted experiments, and multi-armed bandits.

### metrics
- Prometheus HTTP and RED metrics, an expvar request counter, and a Redis-backed per-path request tracker.

### telemetry
- Route `x/exp/event` logs and metrics to log/slog, OpenTelemetry, and Prometheus, plus OpenTelemetry HTTP and SQL tracing helpers.

### crypto/pqc
- Hybrid ML-KEM-768 + X25519 public-key encryption (HPKE) with self-describing envelopes and key rotation.

### security/passkey
- Passkey (WebAuthn) registration and login, with optional HTTP endpoints and a browser client.

### security/password
- Argon2id password hashing, with limits, password requirements, cost upgrades, and migration from bcrypt.

### security/totp
- Authenticator app codes (RFC 6238) and recovery codes.

### security/token
- Prefixed random tokens for API keys, sessions, and reset links, stored as hashes.

### media
- Image, audio, document, and text retrieval, format detection, policy validation, normalization (image resizing, WAV conversion), and text extraction.

### config
- Strict settings from `config.yaml`, a file for each environment, and environment variables that win over both. Secrets come only from variables.

### codec/yaml
- YAML loading with `!include` and `!merge`, confined to the root directory.

### text/mhtml
- Read metadata and a self-contained HTML document from MHTML (RFC 2557) archives.

### types
- Utilities for common types: assert, email, env, list, number, random, safe, sets, states, structs, etc.

---

## Project structure for Microservice

```mermaid
---
title: Go package structure
---
flowchart
    p0[User]

    subgraph b0[microservice]
        adapter
        presentation
        domain
        usecase
    end

    p0 --> presentation
    presentation --> usecase
    usecase --> adapter & domain
```

Other packages

- https://github.com/alextanhongpin/autocomplete
- https://github.com/alextanhongpin/dbtx
- https://github.com/alextanhongpin/errors
- https://github.com/alextanhongpin/money
- https://github.com/alextanhongpin/passwd
- https://github.com/alextanhongpin/passwordless
- https://github.com/alextanhongpin/profane
- https://github.com/alextanhongpin/stringcases
- https://github.com/alextanhongpin/stringdist
- ~https://github.com/alextanhongpin/builder~
- ~https://github.com/alextanhongpin/circuit~
- ~https://github.com/alextanhongpin/clash~
- ~https://github.com/alextanhongpin/constructor~
- ~https://github.com/alextanhongpin/dataloader2~
- ~https://github.com/alextanhongpin/dataloader3~
- ~https://github.com/alextanhongpin/dataloader~
- ~https://github.com/alextanhongpin/getter~
- ~https://github.com/alextanhongpin/goql~
- ~https://github.com/alextanhongpin/mapper~
- ~https://github.com/alextanhongpin/promise~
- ~https://github.com/alextanhongpin/set~
- ~https://github.com/alextanhongpin/transition~
- ~https://github.com/alextanhongpin/typeahead~
