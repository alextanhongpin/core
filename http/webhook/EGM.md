# webhook

## Overview
Implements its own signing scheme over ID, timestamp and body. It does not verify GitHub or Stripe signatures. Reads bodies through [request](../request/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `Handler(h, secrets...)` and `HandlerWithConfig(h, Config)`: verify a request before calling `h`. [webhook.go:Handler] [webhook.go:HandlerWithConfig]
- `Config` and `DefaultConfig(secrets...)`: secrets, maximum age (5 minutes), body limit (10 MiB by default and at most) and error handler. [webhook.go:Config] [webhook.go:DefaultConfig]
- `Verify(r, Config)`: checks a request without the middleware. [webhook.go:Verify]
- `Payload`, `NewPayload(body)` and `NewPayloadFromRequest(r)`. [webhook.go:Payload] [webhook.go:NewPayload] [webhook.go:NewPayloadFromRequest]
- `Payload.SignRequest`, `Payload.Sign` and `Payload.Verify`. [webhook.go:Payload.SignRequest] [webhook.go:Payload.Sign] [webhook.go:Payload.Verify]
- Errors `ErrMissingHeader`, `ErrInvalidID`, `ErrInvalidTimestamp`, `ErrExpired`, `ErrInvalidSignature` and `ErrBodyTooLarge`. [webhook.go:ErrMissingHeader] [webhook.go:ErrInvalidTimestamp] [webhook.go:ErrExpired] [webhook.go:ErrInvalidSignature] [webhook.go:ErrBodyTooLarge]

## Invariants
- The signature covers `<id>.<unix-nano timestamp>.<body>`, and is compared in constant time. [webhook.go:Payload.Sign] [webhook.go:Payload.Verify]
- An ID must not contain a dot, because the signed text would then be ambiguous and match other fields. [webhook.go:parseHeaders] [webhook.go:ErrInvalidID]
- Any configured secret may match any signature header, which allows key rotation. Empty secrets never match, so with no usable secret every request is rejected. [webhook.go:Verify] [webhook.go:Payload.Verify]
- Payloads older than `MaxAge` or more than a minute in the future are rejected; a negative `MaxAge` turns off both checks. [webhook.go:Verify]
- Replays within `MaxAge` are not detected, so remove duplicates by `X-Webhook-Id` if that matters. [webhook.go:HandlerWithConfig]
- `NewPayloadFromRequest` does not verify anything. [webhook.go:NewPayloadFromRequest]
- The body of a signed request must equal `Payload.Body`. [webhook.go:Payload.SignRequest]

## Side Effects
- Reads the request body into memory, up to the body limit, and restores it for the next handler. [webhook.go:Verify] [webhook.go:readBody]
- Replies 413 for a body that is too large, also when an outer `http.MaxBytesHandler` stops it, and 401 for other failures, unless `ErrorHandler` is set. [webhook.go:defaultErrorHandler]
- `SignRequest` sets the ID and timestamp headers and adds one signature header per secret. [webhook.go:Payload.SignRequest]

## Verification
- Run from the `http` directory: `go test ./webhook`
