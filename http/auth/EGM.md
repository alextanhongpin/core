# auth

## Overview
Authenticates requests with HTTP Basic or HMAC-signed JWT bearer tokens, and passes the result to handlers through typed context keys from [contextkey](../contextkey/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `BearerAuth(r) (string, bool)`: reads the bearer token from the `Authorization` header. [auth.go:BearerAuth]
- `BearerHandler(h, secret)`: optional bearer auth. A request without a token passes; an invalid token is rejected. [bearer.go:BearerHandler]
- `BearerHandlerWithConfig(h, BearerAuthConfig)`: with `Secret`, `Optional` and `OnError`. Unlike `BearerHandler`, it rejects a request without a token unless `Optional` is set. [bearer.go:BearerHandlerWithConfig] [bearer.go:BearerAuthConfig]
- `RequireBearerHandler(h)` and `RequireBearerHandlerWithOptions(h, RequireBearerOptions)`: reject requests that have no verified claims in their context. [bearer.go:RequireBearerHandler] [bearer.go:RequireBearerHandlerWithOptions]
- `DefaultBearerErrorHandler`: replies 401 with a `WWW-Authenticate` challenge. [bearer.go:DefaultBearerErrorHandler]
- `BasicHandler(h, credentials)` and `BasicHandlerWithConfig(h, BasicAuthConfig)`: HTTP Basic auth. [basic.go:BasicHandler] [basic.go:BasicHandlerWithConfig]
- `HashPasswordSHA256` and `ComparePasswordHashSHA256`: create and check credential hashes. [basic.go:HashPasswordSHA256] [basic.go:ComparePasswordHashSHA256]
- `NewJWT(secret)` and `NewJWTWithConfig(JWTConfig)`: create a `JWT`; the default method is HS256. [jwt.go:NewJWT] [jwt.go:NewJWTWithConfig]
- `JWT.Sign`, `JWT.Verify`, `JWT.SignWithCustomClaims`, `JWT.VerifyWithCustomClaims`. [jwt.go:JWT.Sign] [jwt.go:JWT.Verify] [jwt.go:JWT.SignWithCustomClaims] [jwt.go:JWT.VerifyWithCustomClaims]
- `Claims`: the registered JWT claims; `Sign` takes them and `Verify` returns them. [jwt.go:Claims]
- Context keys `ClaimsContext`, `UsernameContext` and `LoggerContext`. [context.go:ClaimsContext] [context.go:UsernameContext] [context.go:LoggerContext]
- Errors `ErrMissingToken`, `ErrClaimsInvalid`, `ErrTokenInvalid`, `ErrTokenExpired` and `ErrNoSecret`. [bearer.go:ErrMissingToken] [jwt.go:ErrClaimsInvalid] [jwt.go:ErrTokenInvalid] [jwt.go:ErrTokenExpired] [jwt.go:ErrNoSecret]
- `BasicAuthConfig.Realm`: "Restricted" if empty. `BasicHandler` uses "User Visible Realm". [basic.go:BasicAuthConfig] [basic.go:BasicHandler]

## Invariants
- Verification accepts only the configured signing method and requires an expiry. It checks the issuer when `Issuer` is set. [jwt.go:JWT.VerifyWithCustomClaims]
- `Sign` requires a subject and always overwrites `ExpiresAt` from `ttl`. [jwt.go:JWT.Sign]
- `SignWithCustomClaims` sets no claims, so the caller must set an expiry or verification will fail. [jwt.go:JWT.SignWithCustomClaims]
- Signing and verifying with an empty secret return `ErrNoSecret`. [jwt.go:JWT.Sign] [jwt.go:JWT.VerifyWithCustomClaims]
- `Credentials` must hold hex SHA-256 hashes; plain-text passwords never match. [basic.go:BasicAuthConfig.Credentials]
- Unknown usernames are still compared against a dummy hash, in constant time, so timing does not reveal which users exist. [basic.go:BasicHandlerWithConfig] [basic.go:unknownUserHash]
- `RequireBearerHandler` only checks the context, so a bearer handler must run outside it. [bearer.go:RequireBearerHandlerWithOptions]

## Side Effects
- Stores verified claims or the username in the request context. [bearer.go:BearerHandlerWithConfig] [basic.go:BasicHandlerWithConfig]
- Writes 401 responses and `WWW-Authenticate` headers on failure. [bearer.go:DefaultBearerErrorHandler] [basic.go:BasicHandlerWithConfig]
- Logs verification errors only if the context carries a logger under `LoggerContext`. [bearer.go:DefaultBearerErrorHandler]

## Verification
- Run from the `http` directory: `go test ./auth`
