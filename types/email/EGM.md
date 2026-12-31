# email

## Overview
Checks email address syntax and splits addresses into local part and domain. It does not check that a mailbox or domain exists.

See the [README](./README.md) for examples.

## Interface
- `IsValid(s)` uses the full pattern; `IsValidBasic(s)` uses a simpler one. [email.go:IsValid] [email.go:IsValidBasic]
- `Normalize(s)` trims whitespace and lowercases. [email.go:Normalize]
- `Domain(s)` and `LocalPart(s)` return each side of the address. [email.go:Domain] [email.go:LocalPart]
- `IsBusinessEmail(s)` reports a domain outside a short list of consumer providers. [email.go:IsBusinessEmail]

## Invariants
- Addresses longer than 254 bytes are invalid. [email.go:IsValid] [email.go:IsValidBasic]
- Control characters are invalid, even in a quoted local part, so a valid address cannot inject mail headers. [email.go:IsValid]
- Validators do not trim or lowercase; call `Normalize` first when needed. [email.go:IsValid] [email.go:Normalize]
- Splitting uses the last `@`, because a quoted local part may contain one. [email.go:split]
- `Domain`, `LocalPart` and `IsBusinessEmail` do not validate their input. [email.go:Domain] [email.go:LocalPart] [email.go:IsBusinessEmail]
- The consumer provider list is deliberately short and is not a full database. [email.go:consumerDomains]

## Side Effects
- None

## Verification
- Run from the `types` directory: `go test ./email`
