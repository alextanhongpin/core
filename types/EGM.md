# types

## Overview
One Go module, `github.com/alextanhongpin/core/types`, with 29 small packages for values, collections, validation and text. Packages are independent except that `assert` imports `email` and `mock` imports `structs`.

See the [README](./README.md) for installation and package purposes.

## Subdirectories & Boundaries

### Validation and configuration
- assert: [EGM.md](./assert/EGM.md) - Builds field validation messages; an empty string means valid.
- email: [EGM.md](./email/EGM.md) - Checks address syntax and splits addresses.
- env: [EGM.md](./env/EGM.md) - Reads typed values from environment variables.
- must: [EGM.md](./must/EGM.md) - Panics on errors at startup and in tests.

### Collections and data structures
- list: [EGM.md](./list/EGM.md) - Maps, filters, reduces and groups slices without changing them.
- sets: [EGM.md](./sets/EGM.md) - Generic set, with a mutex-guarded variant.
- queue: [EGM.md](./queue/EGM.md) - Priority queue that can keep only the top items.
- dags: [EGM.md](./dags/EGM.md) - Directed graph with topological sort and cycle detection.
- states: [EGM.md](./states/EGM.md) - Condition counting, ordered steps and an in-memory state machine.

### Numbers, statistics and randomness
- number: [EGM.md](./number/EGM.md) - Clamps, range-checks and rescales numbers.
- vector: [EGM.md](./vector/EGM.md) - Dot product, magnitude and cosine similarity.
- welford: [EGM.md](./welford/EGM.md) - Running mean and variance with outlier detection.
- anomaly: [EGM.md](./anomaly/EGM.md) - Scores bursts and rare actions with fixed memory.
- reservoir: [EGM.md](./reservoir/EGM.md) - Uniform fixed-size sample from a stream.
- random: [EGM.md](./random/EGM.md) - Seedable pseudo-random values; not for secrets.
- safe: [EGM.md](./safe/EGM.md) - Secrets, AES-GCM encryption and HMAC signatures.

### Text, encoding and files
- stringcase: [EGM.md](./stringcase/EGM.md) - Converts between naming conventions, keeping initialisms.
- fstring: [EGM.md](./fstring/EGM.md) - Typed `text/template` strings.
- ahocorasick: [EGM.md](./ahocorasick/EGM.md) - Finds many byte patterns in one scan.
- jsonb: [EGM.md](./jsonb/EGM.md) - Reads and changes decoded JSON in place by path.
- jsonl: [EGM.md](./jsonl/EGM.md) - Reads and appends typed JSON Lines files on disk.
- markdown: [EGM.md](./markdown/EGM.md) - Frontmatter files and a file-backed cache with a time to live.
- urls: [EGM.md](./urls/EGM.md) - Normalizes, compares and hashes URLs; no network calls.
- useragent: [EGM.md](./useragent/EGM.md) - Downloads user-agent strings over HTTP.

### Testing, debugging and lifecycle
- mock: [EGM.md](./mock/EGM.md) - Options and call recording for test doubles.
- structs: [EGM.md](./structs/EGM.md) - Clears fields and lists methods by reflection.
- dump: [EGM.md](./dump/EGM.md) - Pretty-prints Go values.
- tracker: [EGM.md](./tracker/EGM.md) - Logs an operation's steps and duration with `slog`.
- shutdown: [EGM.md](./shutdown/EGM.md) - Runs cleanup callbacks concurrently.

## Verification
- Run from this directory: `go test ./...`
