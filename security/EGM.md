# security

## Overview

Groups packages that prove who a user or client is. There is no code at this level, and each child is its own Go module.

## Subdirectories & Boundaries

- passkey: [./passkey/EGM.md](./passkey/EGM.md) - Passkey (WebAuthn) registration and login, with optional HTTP endpoints and a browser client.
- password: [./password/EGM.md](./password/EGM.md) - Password hashing with Argon2id, limits on hashing, requirements for new passwords, and migration from bcrypt.
- token: [./token/EGM.md](./token/EGM.md) - Random tokens for API keys, sessions and reset links, stored as hashes.
- totp: [./totp/EGM.md](./totp/EGM.md) - Authenticator app codes and recovery codes.
