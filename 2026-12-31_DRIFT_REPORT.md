# EGM drift report: core

*   **Commit:** `d2f7785` (`main`)
*   **Date:** 2026-12-31
*   **Result:** 13 differences: 0 High, 1 Medium, 12 Low. All are unexplained deviations: no commit or comment records them as intended.

## Scope

*   **Compared in full with the source:** the documents of `config`, and of the packages whose code or contract changed in PR #90: `http/auth`, `http/handler`, `http/health`, `http/webhook`, `dsync/cache`, `media`, `metrics`, `text/mhtml`, and `types/email`, `safe`, `stringcase` and `urls`. In `media`, the unchanged files `client.go`, `tool.go`, the audio and image header parsers and the text extraction were not read again.
*   **Checked by script only:** every other document. Their code and text have not changed since the audits in PR #87 and #88 (28 December), apart from dependency versions in `telemetry`, `types` and `dsync`. The script checked all 1,979 citations in the 84 `EGM.md` files, their links, and that every code directory has a contract: no errors. Another script checked links, `package.Symbol` names and signatures in the READMEs, and stated Go versions were compared with `go.mod`: no errors.
*   **Not covered:** claims in the unchanged documents that the earlier audits missed. The Redis behaviour of `dsync` and `metrics` was compared by reading, not by running it.

## config/README.md

*   **[Medium] Unexplained deviation**: `Load` fails when the file of the environment does not exist. The README never says that the file is required, even if nothing differs.
    *   Design: `config/README.md:50` lists `config.<APP_ENV>.yaml` as the second source, without a condition.
    *   Code: `config/config.go:103` returns `APP_ENV is "dev", but there is no config.dev.yaml` (reproduced).
    *   Priority: It stops a program at startup in any environment without its own file.
    *   Proposed action: Design correction

## config/EGM.md

*   **[Low] Unexplained deviation**: An optional secret that is not set is empty text after loading, but the contract says no text is.
    *   Design: `config/EGM.md:18`: "No text is empty after loading, except for `none`".
    *   Code: `config/config.go:251` only checks secrets with `required`; an unset one stays `""` (reproduced).
    *   Priority: `Result` reports it as `not set`; only the wording is too broad.
    *   Proposed action: Design correction

*   **[Low] Unexplained deviation**: A wrong value that comes from a file is quoted in the error.
    *   Design: `config/EGM.md:19`: "errors never quote a file". `config/README.md:73` is accurate: wrong values are quoted, lines and secrets are not.
    *   Code: `config/config.go:271` gives `a must be one of x, y, got "filevalue"` for a value from `config.yaml` (reproduced).
    *   Priority: Known secret fields are never quoted.
    *   Proposed action: Design correction

## http/auth/README.md

*   **[Low] Unexplained deviation**: `Verify` has a third error that the README does not name.
    *   Design: `http/auth/README.md:40-41`: errors wrap `ErrTokenExpired` or `ErrTokenInvalid`.
    *   Code: `http/auth/jwt.go:206` returns `ErrNoSecret` for an empty secret, which matches neither (reproduced). `http/auth/EGM.md` has it.
    *   Priority: The token is still rejected; only code that switches on the error is affected.
    *   Proposed action: Design correction

*   **[Low] Unexplained deviation**: The Go doc of `BasicHandler` names a function that does not exist.
    *   Design: `http/auth/README.md:52` correctly names the context key `UsernameContext`.
    *   Code: `http/auth/basic.go:30` says `auth.UsernameFromContext()`; a search of `http/` finds no such function, only `http/auth/context.go:21`.
    *   Priority: It affects a comment only.
    *   Proposed action: Code change

## http/webhook/README.md

*   **[Low] Unexplained deviation**: The verification steps leave out `ErrInvalidID`.
    *   Design: `http/webhook/README.md:31-33` names `ErrMissingHeader` and `ErrInvalidTimestamp` for the header check. Line 20 says that IDs with a dot are rejected, without the error.
    *   Code: `http/webhook/webhook.go:182` returns `ErrInvalidID`.
    *   Priority: The behaviour is documented; only the name of the error is missing.
    *   Proposed action: Design correction

## http/RELIABILITY.md

*   **[Low] Unexplained deviation**: The example puts the text of a Redis error in the health response, which the `health` README advises against.
    *   Design: `http/health/README.md:33`: "keep error text out of messages in your own checks".
    *   Code: `http/RELIABILITY.md:165` sets `Message: err.Error()`. The built-in checks in `http/health/health.go` log the error and send a generic message.
    *   Priority: The example serves health checks on a private port, but people copy it.
    *   Proposed action: Design correction

## dsync/cache/README.md

*   **[Low] Unexplained deviation**: The README does not mention the file permissions of `FS`.
    *   Design: `dsync/cache/README.md:171-175` describes how files are stored, without modes.
    *   Code: `dsync/cache/fs.go:50` uses 0700 for a new directory and `fs.go:343` uses 0600 for files. `dsync/cache/EGM.md` has this.
    *   Priority: It matters only if another user or group reads the directory.
    *   Proposed action: Design correction

## media/README.md

*   **[Low] Unexplained deviation**: The list of default limits leaves out the 64 MiB limit on decompressed Office documents.
    *   Design: `media/README.md:100-102` lists limits for audio, images and extracted text.
    *   Code: `media/document.go:20` and `:301` return `ErrTooLarge` beyond 64 MiB. `media/EGM.md` has this.
    *   Priority: Few documents are that large, and the error is a documented one.
    *   Proposed action: Design correction

## metrics/EGM.md

*   **[Low] Unexplained deviation**: The contract does not say what `TrackerStatsHandler` does when Redis fails.
    *   Design: `metrics/EGM.md:31` covers failures of `TrackerHandler` only; `metrics/README.md` has neither.
    *   Code: `metrics/handlers.go:77` logs to `slog.Default` and answers a generic 500.
    *   Priority: The Go doc describes it, and it is the safe behaviour.
    *   Proposed action: Design correction

## types/email/README.md

*   **[Low] Unexplained deviation**: The pattern shown for `IsValidBasic` is not the one used.
    *   Design: `types/email/README.md:65` has no `+` after the first two groups and an unescaped dot, so read literally it allows one character on each side.
    *   Code: `types/email/email.go:15`: `[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`.
    *   Priority: The intent is clear, but a copied pattern would be wrong.
    *   Proposed action: Design correction

## types/urls/README.md

*   **[Low] Unexplained deviation**: Neither document says that a backslash counts as a slash when looking for `..`.
    *   Design: `types/urls/README.md:69` and `types/urls/EGM.md:18` mention only a `..` segment.
    *   Code: `types/urls/urls.go:88` splits the path on both `/` and `\`.
    *   Priority: It only makes the check stricter.
    *   Proposed action: Design correction

## README.md

*   **[Low] Unexplained deviation**: The package overview leaves out the security headers middleware.
    *   Design: `README.md:156`: "CORS, recovery, and logging".
    *   Code: `http/middleware/security_headers.go:130` has `NewSecurityHeaders`. `http/EGM.md` lists it.
    *   Priority: Readers can still find it through the package README.
    *   Proposed action: Design correction

## EGM.md

No drift detected

## http/EGM.md

No drift detected

## http/auth/EGM.md

No drift detected

## http/handler/EGM.md

No drift detected

## http/handler/README.md

No drift detected

## http/health/EGM.md

No drift detected

## http/health/README.md

No drift detected

## http/webhook/EGM.md

No drift detected

## dsync/cache/EGM.md

No drift detected

## media/EGM.md

No drift detected

## metrics/README.md

No drift detected

## metrics/cmd/EGM.md

No drift detected

## text/EGM.md

No drift detected

## text/mhtml/EGM.md

No drift detected

## text/mhtml/README.md

No drift detected

## types/email/EGM.md

No drift detected

## types/safe/EGM.md

No drift detected

## types/safe/README.md

No drift detected

## types/stringcase/EGM.md

No drift detected

## types/stringcase/README.md

No drift detected
