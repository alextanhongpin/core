# security

## Overview

Groups packages that prove who a user is. There is no code at this level, and each child is its own Go module.

## Subdirectories & Boundaries

- passkey: [./passkey/EGM.md](./passkey/EGM.md) - Passkey (WebAuthn) registration and login, with optional HTTP endpoints and a browser client.
- password: [./password/EGM.md](./password/EGM.md) - Password hashing with Argon2id, and migration from bcrypt.
