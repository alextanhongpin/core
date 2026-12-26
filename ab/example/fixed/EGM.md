# ab/example/fixed

## Overview

A runnable demo of [`FixedTest`](../../EGM.md). It simulates 10,000 users with made-up outcomes and prints the HTML report. Run it from `ab/` with `go run ./example/fixed > report.html`.

## Interface

- `main` is the command entry point; it takes no flags or arguments. [main.go:main]

## Invariants

- Outcomes use a different hash key (`outcome:` prefix) from the assignment, so they do not depend on it by construction. [main.go:main]

## Side Effects

- Writes the HTML report to standard output. On error it logs and exits with a non-zero status. [main.go:main]

## Verification

- Run: `go test ./...` from `ab/` (the module root)
