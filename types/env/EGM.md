# env

## Overview
Reads environment variables into typed values. Each loader comes in three forms: return an error, fall back to a default, or panic.

See the [README](./README.md) for examples.

## Interface
- `Load`, `LoadOr` and `MustLoad` read one value of any `Parseable` type. [env.go:Load] [env.go:LoadOr] [env.go:MustLoad] [env.go:Parseable]
- `LoadDuration`, `LoadDurationOr` and `MustLoadDuration` read a `time.Duration`. [env.go:LoadDuration] [env.go:LoadDurationOr] [env.go:MustLoadDuration]
- `LoadTime`, `LoadTimeOr` and `MustLoadTime` read a `time.Time` with a layout. [env.go:LoadTime] [env.go:LoadTimeOr] [env.go:MustLoadTime]
- `LoadSlice`, `LoadSliceOr` and `MustLoadSlice` split on a separator and parse each element. [env.go:LoadSlice] [env.go:LoadSliceOr] [env.go:MustLoadSlice]
- `Parse[T](str)` converts a string without reading the environment. [env.go:Parse]
- `Exists`, `IsSet` and `MustExist` check for presence. [env.go:Exists] [env.go:IsSet] [env.go:MustExist]
- `ErrNotSet` and `ErrParseFailed` are the wrapped errors. [env.go:ErrNotSet] [env.go:ErrParseFailed]

## Invariants
- The `Or` forms return the default for a parse error as well as a missing variable, so a typo is silent. [env.go:LoadOr] [env.go:LoadDurationOr] [env.go:LoadTimeOr] [env.go:LoadSliceOr]
- Loaders trim whitespace around values; `Parse` does not. [env.go:Load] [env.go:Parse]
- The whole string must parse: `12abc` is an error. [env.go:Parse]
- A variable set to an empty string counts as set for `Load`, `Exists` and `MustExist`, but not for `IsSet`. [env.go:lookupEnv] [env.go:Exists] [env.go:MustExist] [env.go:IsSet]
- A blank value loads as an empty slice, not an error. [env.go:LoadSlice]
- `MustExist` lists every missing name in one panic. [env.go:MustExist]

## Side Effects
- Reads the process environment on every call; nothing is cached or written. [env.go:lookupEnv] [env.go:Exists]
- The `Must` functions panic on failure. [env.go:MustLoad] [env.go:MustLoadDuration] [env.go:MustLoadTime] [env.go:MustLoadSlice] [env.go:MustExist]

## Verification
- Run from the `types` directory: `go test ./env`
