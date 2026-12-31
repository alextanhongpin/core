// Package passkey adds passkey (WebAuthn) registration and login to a server.
//
// Service runs the ceremonies and works with any transport. NewHandler exposes
// it over HTTP, together with a small browser client. The application supplies
// a CredentialStore and a SessionStore, and decides what a login means (a
// cookie, a token) in HandlerConfig.OnLogin.
//
// Passkeys are used as the only factor, so user verification (biometric or
// PIN) and discoverable credentials are always required. Signatures and
// attestation are checked by github.com/go-webauthn/webauthn.
package passkey

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// DefaultTimeout is how long a user has to finish a ceremony.
const DefaultTimeout = 5 * time.Minute

var (
	// ErrInvalidSession is returned when a ceremony is unknown, expired,
	// already used, or belongs to another user or another kind of ceremony.
	ErrInvalidSession = errors.New("passkey: invalid or expired session")
	// ErrVerification is returned when the authenticator's response is
	// malformed or does not pass verification.
	ErrVerification = errors.New("passkey: verification failed")
	// ErrUnknownCredential is returned when a login uses a passkey that is not
	// in the store, for example because the user removed it.
	ErrUnknownCredential = errors.New("passkey: unknown credential")
	// ErrCredentialExists is returned when a passkey is already registered.
	ErrCredentialExists = errors.New("passkey: credential already exists")
	// ErrClonedAuthenticator is returned when the signature counter did not
	// increase, which means that the private key may have been copied. Synced
	// passkeys do not use the counter and never cause it.
	ErrClonedAuthenticator = errors.New("passkey: authenticator may be cloned")
)

// User is the account that a passkey is registered for.
type User struct {
	// ID is the user handle: 1 to 64 bytes that identify the account and never
	// change. Authenticators store it and may reveal it, so it must not hold
	// personal data such as an email address. The bytes of a random UUID work.
	ID []byte
	// Name tells accounts apart in the passkey picker, such as a username.
	Name string
	// DisplayName is a friendly name. It defaults to Name.
	DisplayName string
}

// Credential is a registered passkey. It holds no secrets and can be stored as
// JSON.
type Credential struct {
	// ID is the credential ID. It is unique across all users.
	ID []byte `json:"id"`
	// UserID is the User.ID of the owner.
	UserID []byte `json:"userId"`
	// CreatedAt is when the passkey was registered.
	CreatedAt time.Time `json:"createdAt"`
	// LastUsedAt is the last login, or zero.
	LastUsedAt time.Time `json:"lastUsedAt,omitzero"`
	// WebAuthn is the full credential record, with the public key, signature
	// counter and backup flags. Store all of it.
	WebAuthn webauthn.Credential `json:"webauthn"`
}

// CredentialStore keeps passkeys. Implementations must be safe for concurrent
// use.
type CredentialStore interface {
	// Credentials returns the user's passkeys, or an empty slice.
	Credentials(ctx context.Context, userID []byte) ([]Credential, error)
	// CreateCredential stores a new passkey. It must return
	// ErrCredentialExists if any user already has a passkey with that ID.
	CreateCredential(ctx context.Context, c Credential) error
	// UpdateCredential replaces the passkey that has the same ID after a
	// login. It must return ErrUnknownCredential, and not create it again, if
	// the passkey was removed in the meantime.
	UpdateCredential(ctx context.Context, c Credential) error
}

// SessionStore keeps the state of a ceremony between begin and finish.
// Implementations must be safe for concurrent use and shared by all replicas.
type SessionStore interface {
	// SaveSession stores data under token for ttl.
	SaveSession(ctx context.Context, token string, data []byte, ttl time.Duration) error
	// TakeSession returns the data and deletes it in one atomic step, so that
	// each challenge is used at most once. It must return ErrInvalidSession if
	// the token is missing or expired.
	TakeSession(ctx context.Context, token string) ([]byte, error)
}

// Config configures a Service.
type Config struct {
	// RPID is the domain that passkeys belong to, without scheme or port, such
	// as "example.com". Passkeys also work on its subdomains. Changing it makes
	// existing passkeys unusable.
	RPID string
	// RPName is the name of the service. It defaults to RPID.
	RPName string
	// Origins lists the exact places a ceremony may run, such as
	// "https://app.example.com", or "android:apk-key-hash:..." for an Android
	// app. An iOS app uses "https://" followed by RPID.
	Origins []string
	// Credentials and Sessions are required. MemoryStore implements both.
	Credentials CredentialStore
	Sessions    SessionStore
	// Timeout limits a ceremony. It defaults to DefaultTimeout.
	Timeout time.Duration
}

// Service runs passkey ceremonies. It is safe for concurrent use.
type Service struct {
	web         *webauthn.WebAuthn
	credentials CredentialStore
	sessions    SessionStore
	timeout     time.Duration
	webOrigins  []string
}

// New returns a Service, or an error if the configuration is invalid.
func New(cfg Config) (*Service, error) {
	if cfg.RPID == "" {
		return nil, errors.New("passkey: RPID is required")
	}
	if cfg.Credentials == nil || cfg.Sessions == nil {
		return nil, errors.New("passkey: Credentials and Sessions are required")
	}
	if cfg.Timeout < 0 {
		return nil, errors.New("passkey: Timeout must not be negative")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.RPName == "" {
		cfg.RPName = cfg.RPID
	}

	var web, app []string
	for _, origin := range cfg.Origins {
		if protocol.IsOpaqueOrigin(origin) {
			app = append(app, origin)
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u.Scheme+"://"+u.Host != origin {
			return nil, fmt.Errorf("passkey: origin %q must be a scheme and host only", origin)
		}
		web = append(web, origin)
	}
	if len(web) == 0 {
		return nil, errors.New("passkey: Origins needs at least one http or https origin")
	}

	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: cfg.Timeout, TimeoutUVD: cfg.Timeout}
	w, err := webauthn.New(&webauthn.Config{
		RPID:            cfg.RPID,
		RPDisplayName:   cfg.RPName,
		RPOrigins:       web,
		RPOpaqueOrigins: app,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		},
		AttestationPreference: protocol.PreferNoAttestation,
		Timeouts:              webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
		// Some password managers return extension results that nobody asked
		// for. This package uses none, so they are harmless.
		ExtensionsUnsolicitedOutputPolicy: protocol.UnsolicitedOutputPolicyIgnore,
	})
	if err != nil {
		return nil, fmt.Errorf("passkey: %w", err)
	}

	return &Service{
		web:         w,
		credentials: cfg.Credentials,
		sessions:    cfg.Sessions,
		timeout:     cfg.Timeout,
		webOrigins:  web,
	}, nil
}

// Ceremony is a registration or login that has begun.
type Ceremony struct {
	// Token identifies the ceremony. Tie it to the client that began it, for
	// example with an HttpOnly cookie, and pass it to the finish method.
	Token string
	// Options is the JSON for the client: {"publicKey": {...}}.
	Options json.RawMessage
}

const (
	kindRegistration = "registration"
	kindLogin        = "login"
)

type session struct {
	Kind string               `json:"kind"`
	Data webauthn.SessionData `json:"data"`
}

// BeginRegistration starts adding a passkey to user. The caller must have
// authenticated the user first: whoever finishes the ceremony can log in as
// them.
func (s *Service) BeginRegistration(ctx context.Context, user User) (*Ceremony, error) {
	existing, err := s.credentials.Credentials(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("passkey: load credentials: %w", err)
	}

	owner := account{user: user, credentials: existing}
	options, data, err := s.web.BeginRegistration(owner,
		webauthn.WithExclusions(webauthn.Credentials(owner.WebAuthnCredentials()).CredentialDescriptors()))
	if err != nil {
		return nil, fmt.Errorf("passkey: begin registration: %w", err)
	}

	return s.begin(ctx, kindRegistration, options, data)
}

// FinishRegistration verifies the client's response and stores the passkey.
// userID must be the user who is authenticated now; it returns
// ErrInvalidSession if another user began the ceremony.
func (s *Service) FinishRegistration(ctx context.Context, userID []byte, token string, response []byte) (*Credential, error) {
	data, err := s.take(ctx, kindRegistration, token)
	if err != nil {
		return nil, err
	}
	if string(data.UserID) != string(userID) {
		return nil, ErrInvalidSession
	}

	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return nil, verificationError(err)
	}
	record, err := s.web.CreateCredential(account{user: User{ID: userID}}, *data, parsed)
	if err != nil {
		return nil, verificationError(err)
	}

	credential := Credential{
		ID:        record.ID,
		UserID:    slices.Clone(userID),
		CreatedAt: time.Now().UTC(),
		WebAuthn:  *record,
	}
	if err := s.credentials.CreateCredential(ctx, credential); err != nil {
		return nil, fmt.Errorf("passkey: store credential: %w", err)
	}

	return &credential, nil
}

// BeginLogin starts a login. It does not ask who the user is: the client offers
// the passkeys it has, so the response does not reveal which accounts exist.
func (s *Service) BeginLogin(ctx context.Context) (*Ceremony, error) {
	options, data, err := s.web.BeginDiscoverableLogin()
	if err != nil {
		return nil, fmt.Errorf("passkey: begin login: %w", err)
	}

	return s.begin(ctx, kindLogin, options, data)
}

// FinishLogin verifies the client's response and returns the passkey that was
// used. Credential.UserID is the user who logged in.
//
// To confirm a sensitive action, run a second login and check that UserID is
// the current user.
func (s *Service) FinishLogin(ctx context.Context, token string, response []byte) (*Credential, error) {
	data, err := s.take(ctx, kindLogin, token)
	if err != nil {
		return nil, err
	}

	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return nil, verificationError(err)
	}
	userID := parsed.Response.UserHandle
	if len(userID) == 0 {
		return nil, fmt.Errorf("%w: response has no user handle", ErrVerification)
	}

	// The user handle is not trusted yet. It only selects the public keys that
	// the signature is checked against.
	credentials, err := s.credentials.Credentials(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("passkey: load credentials: %w", err)
	}
	i := slices.IndexFunc(credentials, func(c Credential) bool {
		return string(c.ID) == string(parsed.RawID)
	})
	if i < 0 {
		return nil, ErrUnknownCredential
	}

	owner := account{user: User{ID: userID}, credentials: credentials[i : i+1]}
	_, record, err := s.web.ValidatePasskeyLogin(func(_, _ []byte) (webauthn.User, error) {
		return owner, nil
	}, *data, parsed)
	if err != nil {
		return nil, verificationError(err)
	}
	if record.Authenticator.CloneWarning {
		return nil, ErrClonedAuthenticator
	}

	credential := credentials[i]
	credential.WebAuthn = *record
	credential.LastUsedAt = time.Now().UTC()
	if err := s.credentials.UpdateCredential(ctx, credential); err != nil {
		return nil, fmt.Errorf("passkey: update credential: %w", err)
	}

	return &credential, nil
}

func (s *Service) begin(ctx context.Context, kind string, options any, data *webauthn.SessionData) (*Ceremony, error) {
	body, err := json.Marshal(options)
	if err != nil {
		return nil, fmt.Errorf("passkey: encode options: %w", err)
	}
	state, err := json.Marshal(session{Kind: kind, Data: *data})
	if err != nil {
		return nil, fmt.Errorf("passkey: encode session: %w", err)
	}

	token := rand.Text()
	if err := s.sessions.SaveSession(ctx, token, state, s.timeout); err != nil {
		return nil, fmt.Errorf("passkey: save session: %w", err)
	}

	return &Ceremony{Token: token, Options: body}, nil
}

func (s *Service) take(ctx context.Context, kind, token string) (*webauthn.SessionData, error) {
	if token == "" {
		return nil, ErrInvalidSession
	}
	state, err := s.sessions.TakeSession(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("passkey: take session: %w", err)
	}

	var v session
	if err := json.Unmarshal(state, &v); err != nil {
		return nil, fmt.Errorf("passkey: decode session: %w", err)
	}
	// The store may expire entries late, so the time is checked here too.
	if v.Kind != kind || !time.Now().Before(v.Data.Expires) {
		return nil, ErrInvalidSession
	}

	return &v.Data, nil
}

// verificationError adds the library's debug information, which is meant for
// logs and not for clients.
func verificationError(err error) error {
	var e *protocol.Error
	if errors.As(err, &e) && e.DevInfo != "" {
		return fmt.Errorf("%w: %w (%s)", ErrVerification, err, e.DevInfo)
	}

	return fmt.Errorf("%w: %w", ErrVerification, err)
}

// account adapts a User to webauthn.User.
type account struct {
	user        User
	credentials []Credential
}

func (a account) WebAuthnID() []byte   { return a.user.ID }
func (a account) WebAuthnName() string { return a.user.Name }

func (a account) WebAuthnDisplayName() string {
	if a.user.DisplayName == "" {
		return a.user.Name
	}

	return a.user.DisplayName
}

func (a account) WebAuthnCredentials() []webauthn.Credential {
	records := make([]webauthn.Credential, len(a.credentials))
	for i, c := range a.credentials {
		records[i] = c.WebAuthn
	}

	return records
}
