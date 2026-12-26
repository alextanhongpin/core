# welford

## Overview
Keeps a running mean and variance and flags values far from the mean, without storing the values.

See the [README](./README.md) for examples.

## Interface
- `NewDetector(threshold)` creates a `WelfordAnomalyDetector`. [welford.go:NewDetector] [welford.go:WelfordAnomalyDetector]
- `WelfordAnomalyDetector.Update(x) bool` reports whether `x` is an anomaly, then adds it. [welford.go:WelfordAnomalyDetector.Update]
- `Count`, `Mean`, `Variance` and `StdDev` return the statistics so far. [welford.go:WelfordAnomalyDetector.Count] [welford.go:WelfordAnomalyDetector.Mean] [welford.go:WelfordAnomalyDetector.Variance] [welford.go:WelfordAnomalyDetector.StdDev]

## Invariants
- A value is scored against earlier values only, before it is added. [welford.go:WelfordAnomalyDetector.Update]
- Nothing is flagged until two earlier values exist with some spread. [welford.go:WelfordAnomalyDetector.Update]
- Variance is the sample variance (n - 1), and 0 with fewer than two values. [welford.go:WelfordAnomalyDetector.Variance]
- The zero value has threshold 0; use `NewDetector`. [welford.go:WelfordAnomalyDetector]
- Not safe for concurrent use. [welford.go:WelfordAnomalyDetector]

## Side Effects
- `Update` changes the detector in place; anomalies are also added to the statistics. [welford.go:WelfordAnomalyDetector.Update]

## Verification
- Run from the `types` directory: `go test ./welford`
