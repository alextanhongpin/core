# ab

## Overview

Go module for A/B testing. It has four independent parts: stable hashing and rollouts, a fixed 50/50 conversion test with an HTML report, a weighted multi-variant experiment engine, and multi-armed bandits. Live state is kept in memory; optional stores only receive writes.

See [README.md](./README.md) for usage and [INTERPRETING_RESULTS.md](./INTERPRETING_RESULTS.md) for reading reports.

## Interface

- `Hash(key, size)` returns a stable bucket in `[0, size)`; `Rollout(key, percentage)` checks the first `percentage` of 100 buckets. [ab.go:Hash] [ab.go:Rollout]
- `NewFixedTest(id)` creates a `FixedTest` with `Expose`, `Convert` and `Report`. [fixed.go:NewFixedTest] [fixed.go:FixedTest.Expose] [fixed.go:FixedTest.Convert] [fixed.go:FixedTest.Report]
- `FixedReport` is a JSON-ready snapshot; `WriteHTML` renders a self-contained page. [fixed.go:FixedReport] [fixed.go:FixedReport.WriteHTML]
- `NewExperimentEngine(store)` creates an `ExperimentEngine` with `CreateExperiment`, `SetStatus`, `AssignVariant`, `RecordConversion` and `GetExperimentResults`; `store` may be nil. [ab.go:NewExperimentEngine] [ab.go:ExperimentEngine.CreateExperiment] [ab.go:ExperimentEngine.SetStatus] [ab.go:ExperimentEngine.AssignVariant] [ab.go:ExperimentEngine.RecordConversion] [ab.go:ExperimentEngine.GetExperimentResults]
- `ExperimentStore` is the persistence interface; `InMemoryExperimentStore` implements it for tests and development. [ab.go:ExperimentStore] [ab.go:NewInMemoryExperimentStore]
- `NewBanditEngine()` and `NewBanditEngineWithStorage(storage, metrics)` create a `BanditEngine`. Main calls are `CreateBanditExperiment`, `SelectArm`, `RecordReward`, `GetBanditResults`, `GetExperimentRecommendation` and `StopExperiment`. [bandit.go:NewBanditEngine] [bandit.go:NewBanditEngineWithStorage] [bandit.go:BanditEngine.CreateBanditExperiment] [bandit.go:BanditEngine.SelectArm] [bandit.go:BanditEngine.RecordReward] [bandit.go:BanditEngine.GetBanditResults] [bandit.go:BanditEngine.GetExperimentRecommendation] [bandit.go:BanditEngine.StopExperiment]
- `BanditEngine` also has `Experiments`, `Metrics` and `DeleteExperiment`. [bandit.go:BanditEngine.Experiments] [bandit.go:BanditEngine.Metrics] [bandit.go:BanditEngine.DeleteExperiment]
- `BanditAlgorithm` values are `EpsilonGreedy`, `UCB`, `ThompsonSampling` and `BayesianBandit`; the last two use the same selection code. [bandit.go:BanditAlgorithm] [bandit.go:BanditEngine.SelectArm]
- `BanditStorage` is the bandit persistence interface; `InMemoryBanditStorage` implements it. [bandit.go:BanditStorage] [bandit.go:NewInMemoryBanditStorage]
- Subdirectory: [example/fixed](./example/fixed/EGM.md), a demo that prints an HTML report. [example/fixed/main.go:main]

## Invariants

- `Hash` panics when `size` is 0. [ab.go:Hash]
- `FixedTest`, `ExperimentEngine` and `BanditEngine` guard their state with a mutex and are safe for concurrent use. Do not copy a `FixedTest`. [fixed.go:FixedTest] [ab.go:ExperimentEngine] [bandit.go:BanditEngine]
- In a `FixedTest`, a user must be exposed before converting. Repeat exposures and conversions are counted once. [fixed.go:FixedTest.Expose] [fixed.go:FixedTest.Convert]
- A `FixedReport` is significant only when each arm has at least 10 conversions and 10 non-conversions and the p-value is below 0.05. [fixed.go:FixedTest.Report]
- Experiments need unique, non-empty variant IDs, non-negative weights that sum to 1 (within 0.001) and a target percentage in `(0, 1]`. [ab.go:ExperimentEngine.CreateExperiment]
- The engines own the experiment passed to them; callers must not change it afterwards. [ab.go:ExperimentEngine.CreateExperiment] [bandit.go:BanditEngine.CreateBanditExperiment]
- Only active experiments assign users. `AssignVariant` returns `nil, nil` for a user who is not targeted, and an existing assignment never changes. [ab.go:ExperimentEngine.AssignVariant]
- A conversion needs an existing assignment and, if the event names a variant, it must match. Each user converts at most once in the counts. [ab.go:ExperimentEngine.RecordConversion]
- The first variant is the control in result tests. [ab.go:ExperimentEngine.GetExperimentResults]
- Bandit arms need unique, non-empty IDs and non-negative priors; `Epsilon` must be in `[0, 1]`. Zero selects a default: 0.1 for `Epsilon`, 2 for the UCB `Confidence`, and 1 for each prior. So pure greedy selection is not possible. [bandit.go:BanditEngine.CreateBanditExperiment]
- The engines store `Experiment.StartTime`, `EndTime`, `MinSampleSize` and `MinDetectableEffect` but never act on them. Only the status starts or stops an experiment. [ab.go:Experiment]
- `RecordReward` still updates a stopped experiment, so late rewards count; only `SelectArm` is refused. [bandit.go:BanditEngine.RecordReward] [bandit.go:BanditEngine.SelectArm]
- Call `RecordReward` once per `SelectArm`; the engine does not check this. [bandit.go:BanditEngine.SelectArm] [bandit.go:BanditEngine.RecordReward]

## Side Effects

- Creating experiments, assigning users and recording conversions change in-memory state, and call the store while holding the engine lock. The store is written first, so a store error leaves the counts unchanged. [ab.go:ExperimentEngine.CreateExperiment] [ab.go:ExperimentEngine.AssignVariant] [ab.go:ExperimentEngine.RecordConversion]
- `SetStatus` changes memory only; it does not call the store. [ab.go:ExperimentEngine.SetStatus]
- `SelectArm` and `RecordReward` update memory before calling storage, so a storage error is returned after the counts have already changed. [bandit.go:BanditEngine.SelectArm] [bandit.go:BanditEngine.RecordReward]
- `StopExperiment` and `DeleteExperiment` change memory only. [bandit.go:BanditEngine.StopExperiment] [bandit.go:BanditEngine.DeleteExperiment]
- `WriteHTML` writes to the caller's `io.Writer`. [fixed.go:FixedReport.WriteHTML]

## Verification

- Run: `go test ./...` from `ab/`
