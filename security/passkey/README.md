# security/passkey

Add passkey (WebAuthn) registration and login to a server.

```sh
go get github.com/alextanhongpin/core/security/passkey
```

Requires Go 1.26+. Signatures and attestation are checked by
[go-webauthn](https://github.com/go-webauthn/webauthn).

There are three ways to use it:

| You have | Use |
| --- | --- |
| A Go HTTP server and a website | `NewHandler` and the browser client it serves |
| A mobile app, or a server in another language | The HTTP endpoints of `NewHandler` |
| gRPC, GraphQL or your own routes | `Service` directly |

## Quick start

```go
store := passkey.NewMemoryStore() // development only, see Storage

service, err := passkey.New(passkey.Config{
	RPID:        "example.com",
	RPName:      "Example",
	Origins:     []string{"https://app.example.com"},
	Credentials: store,
	Sessions:    store,
})

handler, err := passkey.NewHandler(passkey.HandlerConfig{
	Service: service,
	// Who is adding a passkey? Read your own session.
	CurrentUser: func(r *http.Request) (passkey.User, error) {
		u, ok := currentUser(r)
		if !ok {
			return passkey.User{}, passkey.ErrUnauthenticated
		}
		return passkey.User{ID: u.ID[:], Name: u.Username}, nil
	},
	// The passkey is valid: start your own session for c.UserID.
	OnLogin: func(w http.ResponseWriter, r *http.Request, c *passkey.Credential) error {
		return startSession(w, r, c.UserID)
	},
	OnError: func(r *http.Request, err error) { slog.WarnContext(r.Context(), "passkey", "err", err) },
})

mux.Handle("/auth/passkeys/", http.StripPrefix("/auth/passkeys", handler))
```

In the browser:

```html
<input name="username" autocomplete="username webauthn">
<script type="module">
  import { isSupported, login, register } from "/auth/passkeys/client.js";

  addButton.onclick = () => register();        // while logged in
  loginButton.onclick = async () => {
    const result = await login();              // whatever OnLogin wrote
  };
</script>
```

`login({ autofill: true, signal })` offers passkeys inside the input instead of a
dialog. Abort the signal before you start another ceremony. The server forgets
the ceremony after `Config.Timeout` (5 minutes by default), so call it again if
the page stays open longer.

The client needs `PublicKeyCredential.parseCreationOptionsFromJSON`; check
`isSupported()`. For older browsers, use a library such as
`@simplewebauthn/browser` with the `publicKey` object from the begin endpoints.

## HTTP endpoints

| Route | Request | Success |
| --- | --- | --- |
| `POST /register/begin` | empty, logged in | `{"publicKey": {...}}` |
| `POST /register/finish` | the new credential as JSON | 204, or what `OnRegister` writes |
| `POST /login/begin` | empty | `{"publicKey": {...}}` |
| `POST /login/finish` | the assertion as JSON | what `OnLogin` writes |
| `GET /client.js` | | the browser client |

The begin endpoints set an `HttpOnly` cookie that the finish endpoints need, so
native clients must keep cookies between the two calls. The credential JSON is
the standard WebAuthn format (`PublicKeyCredential.toJSON()`), which the Android
Credential Manager also takes and returns.

Errors are `{"error": "<code>"}`:

| Status | Code |
| --- | --- |
| 400 | `invalid_session`: expired, already used, or no cookie. Begin again. |
| 401 | `unauthenticated`, `verification_failed`, `unknown_credential` |
| 403 | `cross_origin`: the browser's origin is not in `Origins` |
| 409 | `credential_exists` |
| 413 | `body_too_large` |
| 500 | `internal`: details go to `OnError` only |

If the page and the API have different origins on the same site, also add CORS
headers with credentials to the API. Pages on another site cannot send the
cookie.

## Mobile apps

- **Android:** add the app's `android:apk-key-hash:...` to `Origins`, and serve
  `/.well-known/assetlinks.json` on the RP ID domain.
- **iOS:** add `https://<RPID>` to `Origins`, and serve
  `/.well-known/apple-app-site-association` with `webcredentials` on that domain.

## Without HTTP

```go
c, err := service.BeginLogin(ctx)
// Send c.Options to the client. Keep c.Token tied to that client.

credential, err := service.FinishLogin(ctx, c.Token, response)
// credential.UserID has logged in.
```

`BeginRegistration(ctx, user)` and `FinishRegistration(ctx, userID, token, response)`
work the same way.

## Storage

`MemoryStore` is for development. In production, implement two interfaces.

**`CredentialStore`** belongs in your database. `Credential` can be stored as JSON
next to the columns you query:

```sql
CREATE TABLE passkeys (
    id      bytea PRIMARY KEY, -- Credential.ID, unique across all users
    user_id bytea NOT NULL,    -- Credential.UserID
    data    jsonb NOT NULL     -- the whole Credential
);
CREATE INDEX ON passkeys (user_id);
```

Return `ErrCredentialExists` on a duplicate `id`, and `ErrUnknownCredential` when
an update changes no row. List and delete passkeys with your own queries, and
delete them with the account: a passkey in the store can always log in.

**`SessionStore`** holds ceremonies for a few minutes and must be shared by all
replicas. With Redis 6.2+:

```go
type RedisSessions struct{ Client *redis.Client }

func (s RedisSessions) SaveSession(ctx context.Context, token string, data []byte, ttl time.Duration) error {
	return s.Client.Set(ctx, "passkey:"+token, data, ttl).Err()
}

func (s RedisSessions) TakeSession(ctx context.Context, token string) ([]byte, error) {
	data, err := s.Client.GetDel(ctx, "passkey:"+token).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, passkey.ErrInvalidSession
	}
	return data, err
}
```

## Errors and pitfalls

- `RPID` cannot change later: existing passkeys stop working.
- `User.ID` is saved on the user's device. Use random bytes such as a UUID, never
  an email address.
- Only call `BeginRegistration` for a user who is logged in, ideally recently.
  Anyone who can add a passkey can take over the account.
- To confirm a sensitive action, run another login and check that the returned
  `UserID` is the current user.
- `login/begin` is public and writes to the session store. Rate-limit it.
- `ErrClonedAuthenticator` rejects a security key whose counter went backwards.
  Synced passkeys always send zero and are not affected.
- Users lose devices. Let them register several passkeys, and keep another way to
  recover the account.
- Passkeys need HTTPS, except on `localhost`. Set `InsecureCookies` only for
  local development in browsers that refuse `Secure` cookies there.
