# clientip

## Overview
Works out the real client address without trusting headers that clients can forge. Built on [contextkey](../contextkey/EGM.md).

Usage examples: [README.md](./README.md).

## Interface
- `New(Config)` and `MustNew(Config)`: build the middleware; `MustNew` panics on invalid configuration. [clientip.go:New] [clientip.go:MustNew]
- `Config` has `TrustedProxies` and `Header` (default `X-Forwarded-For`). [clientip.go:Config]
- `FromContext(ctx) (netip.Addr, bool)`: returns the stored client IP. [clientip.go:FromContext]
- `RateLimitKey(addr)`: the address for IPv4, the /64 prefix for IPv6, `""` for the zero address. [clientip.go:RateLimitKey]

## Invariants
- The header is read only when the direct peer is in `TrustedProxies`. [clientip.go:resolver.resolve]
- `X-Forwarded-For` is read from right to left. The first untrusted address is the client; a malformed entry stops the walk. [clientip.go:resolver.resolve]
- Any other header must hold exactly one valid address, otherwise the peer is used. [clientip.go:resolver.resolve]
- The `Forwarded` header, invalid prefixes, and IPv4-mapped prefixes wider than all of IPv4 are configuration errors. [clientip.go:newResolver]
- Addresses are stored without a zone, and IPv4-mapped IPv6 is stored as IPv4. [clientip.go:parseAddr]

## Side Effects
- Stores the client IP in the request context; `r.RemoteAddr` is not changed. Nothing is stored if the peer has no IP address. [clientip.go:New]

## Verification
- Run from the `http` directory: `go test ./clientip`
