# ratelimit

## Overview
Limits how often each key may act. State is local to the process, so each replica has its own limit.

For installation and examples, see the [README](./README.md).

## Interface
- `FixedWindow` / `NewFixedWindow(cfg)` / `MustNewFixedWindow(cfg)`: counts requests per period. [fixed_window.go:FixedWindow] [fixed_window.go:NewFixedWindow] [fixed_window.go:MustNewFixedWindow]
- `GCRA` / `NewGCRA(cfg)` / `MustNewGCRA(cfg)`: spaces requests evenly, with optional burst. [gcra.go:GCRA] [gcra.go:NewGCRA] [gcra.go:MustNewGCRA]
- Both have `Allow(key)` and `AllowN(key, n)`, which return a bool. [fixed_window.go:FixedWindow.Allow] [fixed_window.go:FixedWindow.AllowN] [gcra.go:GCRA.Allow] [gcra.go:GCRA.AllowN]
- Both have `Limit(key)` and `LimitN(key, n)`, which return a `Result`. [fixed_window.go:FixedWindow.Limit] [fixed_window.go:FixedWindow.LimitN] [gcra.go:GCRA.Limit] [gcra.go:GCRA.LimitN] [ratelimit.go:Result] [ratelimit.go:Result.String]
- Both have `Clear()`, which removes expired keys, and `Size()`. [fixed_window.go:FixedWindow.Clear] [fixed_window.go:FixedWindow.Size] [gcra.go:GCRA.Clear] [gcra.go:GCRA.Size]
- `Config`, `DefaultConfig`, `WithDefaults`, `Validate`: limit, period and burst. [ratelimit.go:Config] [ratelimit.go:DefaultConfig] [ratelimit.go:Config.WithDefaults] [ratelimit.go:Config.Validate]
- `Func(fn, cfg)`: returns `ErrTooManyRequests` instead of calling `fn` when over the limit. [func.go:Func] [func.go:FuncConfig] [ratelimit.go:ErrTooManyRequests]
- `HTTP(next, cfg)`: answers 429 with `Retry-After` when over the limit. [func.go:HTTP]

## Invariants
- Call `Clear` regularly if keys are unbounded; nothing removes expired keys on its own. [fixed_window.go:FixedWindow.Clear] [gcra.go:GCRA.Clear]
- An empty key or a negative `n` is always denied. [fixed_window.go:FixedWindow.LimitN] [gcra.go:GCRA.LimitN]
- `n` is taken as a whole or not at all. [fixed_window.go:FixedWindow.LimitN] [gcra.go:GCRA.LimitN]
- GCRA always denies `n` greater than `Burst + 1`, with a zero `RetryAfter`, because waiting cannot help. `FixedWindow` always denies `n` greater than its limit too, but its `RetryAfter` is the rest of the window, so do not retry such a request. [gcra.go:GCRA.LimitN] [fixed_window.go:FixedWindow.LimitN]
- `FixedWindow` ignores `Burst`. [fixed_window.go:NewFixedWindow]
- Time is measured with the monotonic clock, so wall-clock changes have no effect. [fixed_window.go:FixedWindow.elapsed] [gcra.go:GCRA.elapsed]

## Side Effects
- An allowed request updates in-memory state under a mutex. A denied `FixedWindow` request can also start the window of a new key. `LimitN(key, 0)` does not create a key. [fixed_window.go:FixedWindow.LimitN] [gcra.go:GCRA.LimitN]
- `HTTP` sets `X-RateLimit-*` headers on allowed requests. If `KeyFn` fails, it logs the error with `slog` and answers 500 without its text. [func.go:HTTP]

## Verification
- Run from this directory: `go test ./...`
