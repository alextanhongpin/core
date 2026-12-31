# security/passkey

## Overview

Go module for passkey (WebAuthn) registration and login. `Service` runs the ceremonies on any transport; `NewHandler` adds HTTP endpoints and a browser client. It wraps `github.com/go-webauthn/webauthn`. See [README.md](./README.md) for integration steps.

## Interface

- `New(Config)` returns a `Service`. [passkey.go:New] [passkey.go:Config] [passkey.go:Service]
- `BeginRegistration` and `BeginLogin` return a `Ceremony`: a token to keep and options for the client. [passkey.go:Service.BeginRegistration] [passkey.go:Service.BeginLogin] [passkey.go:Ceremony]
- `FinishRegistration` and `FinishLogin` verify the response and return the `Credential`. [passkey.go:Service.FinishRegistration] [passkey.go:Service.FinishLogin] [passkey.go:Credential]
- The application implements `CredentialStore` and `SessionStore`. `MemoryStore` implements both for development. [passkey.go:CredentialStore] [passkey.go:SessionStore] [memory.go:MemoryStore]
- `NewHandler(HandlerConfig)` serves `/register/*`, `/login/*` and `/client.js`. The application supplies `CurrentUser` and `OnLogin`. [handler.go:NewHandler] [handler.go:HandlerConfig]
- `client.js` exports `register`, `login`, `isSupported` and `PasskeyError`. [client.js:register] [client.js:login]
- Errors: `ErrInvalidSession`, `ErrVerification`, `ErrUnknownCredential`, `ErrCredentialExists`, `ErrClonedAuthenticator` and `ErrUnauthenticated`. [passkey.go:ErrInvalidSession] [passkey.go:ErrVerification] [passkey.go:ErrUnknownCredential] [passkey.go:ErrCredentialExists] [passkey.go:ErrClonedAuthenticator] [handler.go:ErrUnauthenticated]

## Invariants

- User verification and discoverable credentials are always required, because a passkey is the only factor. [passkey.go:New]
- A ceremony can be finished once, before it expires, and only as the kind it began as. A failed attempt uses it up. [passkey.go:Service.take]
- A registration can be finished only by the user who began it. [passkey.go:Service.FinishRegistration]
- Responses are accepted only from the exact `Origins`. [passkey.go:Config]
- Login never asks for a username, so it does not reveal which accounts exist. [passkey.go:Service.BeginLogin]
- A login whose signature counter does not increase is rejected and not saved. [passkey.go:Service.FinishLogin]
- Store errors are never reported as failed verification. [passkey.go:Service.FinishLogin]
- HTTP clients receive only an error code; details go to `OnError`. [handler.go:errorStatus]

## Side Effects

- Writes to the two stores that the application supplies. [passkey.go:Service]
- Sets and clears the cookies `__Host-passkey-registration` and `__Host-passkey-login`. [handler.go:handler.cookie]

## Verification

- Run: `go test ./...` from `security/passkey/`. The tests use a virtual authenticator; `client.js` has no automated test.
