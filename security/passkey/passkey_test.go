package passkey_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alextanhongpin/core/security/passkey"
	virtual "github.com/descope/virtualwebauthn"
)

const origin = "https://app.example.com"

var alice = passkey.User{ID: []byte("user-alice"), Name: "alice"}

// jsonStore stores credentials as JSON, as a database would, so the tests also
// cover the round trip.
type jsonStore struct {
	*passkey.MemoryStore
	err error
}

func (s *jsonStore) Credentials(ctx context.Context, userID []byte) ([]passkey.Credential, error) {
	if s.err != nil {
		return nil, s.err
	}
	list, err := s.MemoryStore.Credentials(ctx, userID)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	var out []passkey.Credential
	return out, json.Unmarshal(b, &out)
}

func config(store *jsonStore) passkey.Config {
	return passkey.Config{
		RPID:        "example.com",
		Origins:     []string{origin},
		Credentials: store,
		Sessions:    store,
	}
}

func setup(t *testing.T) (*passkey.Service, *jsonStore) {
	t.Helper()
	store := &jsonStore{MemoryStore: passkey.NewMemoryStore()}
	svc, err := passkey.New(config(store))
	if err != nil {
		t.Fatal(err)
	}
	return svc, store
}

// device is an authenticator with one key, used from one origin.
type device struct {
	rp   virtual.RelyingParty
	auth virtual.Authenticator
	cred virtual.Credential
}

func newDevice(user passkey.User) *device {
	return &device{
		rp:   virtual.RelyingParty{ID: "example.com", Name: "example.com", Origin: origin},
		auth: virtual.NewAuthenticatorWithOptions(virtual.AuthenticatorOptions{UserHandle: user.ID}),
		cred: virtual.NewCredential(virtual.KeyTypeEC2),
	}
}

func (d *device) create(t testing.TB, options []byte) []byte {
	t.Helper()
	opts, err := virtual.ParseAttestationOptions(string(options))
	if err != nil {
		t.Fatal(err)
	}
	return []byte(virtual.CreateAttestationResponse(d.rp, d.auth, d.cred, *opts))
}

func (d *device) get(t testing.TB, options []byte) []byte {
	t.Helper()
	opts, err := virtual.ParseAssertionOptions(string(options))
	if err != nil {
		t.Fatal(err)
	}
	return []byte(virtual.CreateAssertionResponse(d.rp, d.auth, d.cred, *opts))
}

func register(t *testing.T, svc *passkey.Service, user passkey.User, d *device) (*passkey.Credential, error) {
	t.Helper()
	c, err := svc.BeginRegistration(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	return svc.FinishRegistration(t.Context(), user.ID, c.Token, d.create(t, c.Options))
}

func login(t *testing.T, svc *passkey.Service, d *device) (*passkey.Credential, error) {
	t.Helper()
	c, err := svc.BeginLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return svc.FinishLogin(t.Context(), c.Token, d.get(t, c.Options))
}

func mustRegister(t *testing.T, svc *passkey.Service, user passkey.User) *device {
	t.Helper()
	d := newDevice(user)
	if _, err := register(t, svc, user, d); err != nil {
		t.Fatal(err)
	}
	return d
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got error %v, want %v", err, want)
	}
}

func TestRegisterAndLogin(t *testing.T) {
	svc, store := setup(t)
	d := mustRegister(t, svc, alice)

	for count := range uint32(2) {
		d.cred.Counter = count + 1
		got, err := login(t, svc, d)
		if err != nil {
			t.Fatal(err)
		}
		if string(got.UserID) != string(alice.ID) {
			t.Fatalf("logged in as %q", got.UserID)
		}
	}

	list, _ := store.Credentials(t.Context(), alice.ID)
	if len(list) != 1 || list[0].LastUsedAt.IsZero() || list[0].WebAuthn.Authenticator.SignCount != 2 {
		t.Fatalf("login was not saved: %+v", list)
	}
}

func TestOptions(t *testing.T) {
	svc, _ := setup(t)
	d := mustRegister(t, svc, alice)

	c, err := svc.BeginRegistration(t.Context(), alice)
	if err != nil {
		t.Fatal(err)
	}
	var creation struct {
		PublicKey struct {
			AuthenticatorSelection struct{ ResidentKey, UserVerification string }
		}
	}
	if err := json.Unmarshal(c.Options, &creation); err != nil {
		t.Fatal(err)
	}
	if s := creation.PublicKey.AuthenticatorSelection; s.ResidentKey != "required" || s.UserVerification != "required" {
		t.Errorf("selection = %+v", s)
	}
	opts, err := virtual.ParseAttestationOptions(string(c.Options))
	if err != nil {
		t.Fatal(err)
	}
	if !d.cred.IsExcludedForAttestation(*opts) {
		t.Error("the existing passkey is not excluded")
	}

	l, err := svc.BeginLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var request struct{ PublicKey map[string]any }
	if err := json.Unmarshal(l.Options, &request); err != nil {
		t.Fatal(err)
	}
	if request.PublicKey["userVerification"] != "required" || request.PublicKey["allowCredentials"] != nil {
		t.Errorf("request options = %v", request.PublicKey)
	}
}

func TestRejectedResponses(t *testing.T) {
	tests := map[string]struct {
		change func(*device)
		want   error
	}{
		"phishing origin": {func(d *device) { d.rp.Origin = "https://evil.com" }, passkey.ErrVerification},
		"other subdomain": {func(d *device) { d.rp.Origin = "https://evil.example.com" }, passkey.ErrVerification},
		"other RP ID":     {func(d *device) { d.rp.ID = "evil.com" }, passkey.ErrVerification},
		"not verified":    {func(d *device) { d.auth.Options.UserNotVerified = true }, passkey.ErrVerification},
		"not present":     {func(d *device) { d.auth.Options.UserNotPresent = true }, passkey.ErrVerification},
	}
	for name, tc := range tests {
		t.Run("register "+name, func(t *testing.T) {
			svc, store := setup(t)
			d := newDevice(alice)
			tc.change(d)
			_, err := register(t, svc, alice, d)
			wantErr(t, err, tc.want)
			if list, _ := store.Credentials(t.Context(), alice.ID); len(list) != 0 {
				t.Fatal("a rejected passkey was stored")
			}
		})
		t.Run("login "+name, func(t *testing.T) {
			svc, _ := setup(t)
			d := mustRegister(t, svc, alice)
			tc.change(d)
			_, err := login(t, svc, d)
			wantErr(t, err, tc.want)
		})
	}

	loginOnly := map[string]struct {
		change func(*device)
		want   error
	}{
		"wrong key": {func(d *device) {
			d.cred.Key = virtual.NewCredential(virtual.KeyTypeEC2).Key
		}, passkey.ErrVerification},
		"no user handle":  {func(d *device) { d.auth.Options.UserHandle = nil }, passkey.ErrVerification},
		"unknown passkey": {func(d *device) { d.cred.ID = []byte("0123456789abcdef") }, passkey.ErrUnknownCredential},
		"other user":      {func(d *device) { d.auth.Options.UserHandle = []byte("user-bob") }, passkey.ErrUnknownCredential},
		"backup eligible": {func(d *device) { d.auth.Options.BackupEligible = true }, passkey.ErrVerification},
	}
	for name, tc := range loginOnly {
		t.Run("login "+name, func(t *testing.T) {
			svc, _ := setup(t)
			d := mustRegister(t, svc, alice)
			tc.change(d)
			_, err := login(t, svc, d)
			wantErr(t, err, tc.want)
		})
	}
}

func TestMalformedResponse(t *testing.T) {
	svc, _ := setup(t)
	for _, body := range []string{"", "null", "{}", "[]", `{"id":"x"`} {
		r, err := svc.BeginRegistration(t.Context(), alice)
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.FinishRegistration(t.Context(), alice.ID, r.Token, []byte(body))
		wantErr(t, err, passkey.ErrVerification)

		l, err := svc.BeginLogin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.FinishLogin(t.Context(), l.Token, []byte(body))
		wantErr(t, err, passkey.ErrVerification)
	}
}

func TestClonedAuthenticator(t *testing.T) {
	svc, _ := setup(t)
	d := mustRegister(t, svc, alice)
	d.cred.Counter = 5
	if _, err := login(t, svc, d); err != nil {
		t.Fatal(err)
	}
	d.cred.Counter = 4
	_, err := login(t, svc, d)
	wantErr(t, err, passkey.ErrClonedAuthenticator)
}

func TestSessionIsSingleUse(t *testing.T) {
	svc, _ := setup(t)
	d := mustRegister(t, svc, alice)
	c, err := svc.BeginLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	response := d.get(t, c.Options)
	if _, err := svc.FinishLogin(t.Context(), c.Token, response); err != nil {
		t.Fatal(err)
	}
	_, err = svc.FinishLogin(t.Context(), c.Token, response)
	wantErr(t, err, passkey.ErrInvalidSession)
}

func TestSessionMismatch(t *testing.T) {
	svc, _ := setup(t)
	d := mustRegister(t, svc, alice)

	t.Run("other user", func(t *testing.T) {
		c, _ := svc.BeginRegistration(t.Context(), alice)
		_, err := svc.FinishRegistration(t.Context(), []byte("user-bob"), c.Token, newDevice(alice).create(t, c.Options))
		wantErr(t, err, passkey.ErrInvalidSession)
	})
	t.Run("other ceremony", func(t *testing.T) {
		c, _ := svc.BeginRegistration(t.Context(), alice)
		_, err := svc.FinishLogin(t.Context(), c.Token, d.get(t, c.Options))
		wantErr(t, err, passkey.ErrInvalidSession)
	})
	t.Run("other challenge", func(t *testing.T) {
		a, _ := svc.BeginLogin(t.Context())
		b, _ := svc.BeginLogin(t.Context())
		_, err := svc.FinishLogin(t.Context(), a.Token, d.get(t, b.Options))
		wantErr(t, err, passkey.ErrVerification)
	})
	t.Run("missing", func(t *testing.T) {
		for _, token := range []string{"", "unknown"} {
			_, err := svc.FinishLogin(t.Context(), token, nil)
			wantErr(t, err, passkey.ErrInvalidSession)
		}
	})
}

// lateStore never expires sessions by itself.
type lateStore struct{ *passkey.MemoryStore }

func (s lateStore) SaveSession(ctx context.Context, token string, data []byte, _ time.Duration) error {
	return s.MemoryStore.SaveSession(ctx, token, data, 24*time.Hour)
}

func TestSessionExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, store := setup(t)
		for _, sessions := range []passkey.SessionStore{store, lateStore{store.MemoryStore}} {
			cfg := config(store)
			cfg.Sessions = sessions
			svc, err := passkey.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			c, err := svc.BeginLogin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(passkey.DefaultTimeout + time.Second)
			_, err = svc.FinishLogin(t.Context(), c.Token, nil)
			wantErr(t, err, passkey.ErrInvalidSession)
		}
	})
}

func TestCredentialIDIsUnique(t *testing.T) {
	svc, _ := setup(t)
	d := mustRegister(t, svc, alice)
	_, err := register(t, svc, passkey.User{ID: []byte("user-bob"), Name: "bob"}, d)
	wantErr(t, err, passkey.ErrCredentialExists)
}

func TestStoreErrorIsNotAVerificationError(t *testing.T) {
	svc, store := setup(t)
	d := mustRegister(t, svc, alice)
	store.err = errors.New("database is down")
	_, err := login(t, svc, d)
	wantErr(t, err, store.err)
	if errors.Is(err, passkey.ErrVerification) || errors.Is(err, passkey.ErrUnknownCredential) {
		t.Fatalf("store error is reported as a failed login: %v", err)
	}
}

func TestAndroidOrigin(t *testing.T) {
	const app = "android:apk-key-hash:7d1043473d55bfa90e8530d35801d4e381bc69f0"
	store := &jsonStore{MemoryStore: passkey.NewMemoryStore()}
	cfg := config(store)
	cfg.Origins = append(cfg.Origins, app)
	svc, err := passkey.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	d := newDevice(alice)
	d.rp.Origin = app
	if _, err := register(t, svc, alice, d); err != nil {
		t.Fatal(err)
	}
	if _, err := login(t, svc, d); err != nil {
		t.Fatal(err)
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	tests := map[string]func(*passkey.Config){
		"no RPID":         func(c *passkey.Config) { c.RPID = "" },
		"RPID is a URL":   func(c *passkey.Config) { c.RPID = "https://example.com" },
		"no origins":      func(c *passkey.Config) { c.Origins = nil },
		"trailing slash":  func(c *passkey.Config) { c.Origins = []string{origin + "/"} },
		"origin has path": func(c *passkey.Config) { c.Origins = []string{origin + "/login"} },
		"bare host":       func(c *passkey.Config) { c.Origins = []string{origin, "app.example.com"} },
		"no credentials":  func(c *passkey.Config) { c.Credentials = nil },
		"no sessions":     func(c *passkey.Config) { c.Sessions = nil },
		"timeout":         func(c *passkey.Config) { c.Timeout = -1 },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := config(&jsonStore{MemoryStore: passkey.NewMemoryStore()})
			change(&cfg)
			if _, err := passkey.New(cfg); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestInvalidUserID(t *testing.T) {
	svc, _ := setup(t)
	for _, id := range [][]byte{nil, slices.Repeat([]byte("x"), 65)} {
		if _, err := svc.BeginRegistration(t.Context(), passkey.User{ID: id, Name: "x"}); err == nil {
			t.Errorf("user ID of %d bytes was accepted", len(id))
		}
	}
}
