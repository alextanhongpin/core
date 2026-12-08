// Package pqc provides quantum-safe public-key encryption behind a small,
// algorithm-agile API.
//
// It wraps the standard library's HPKE (RFC 9180, crypto/hpke) and defaults to
// the hybrid ML-KEM-768 + X25519 KEM. A hybrid KEM stays secure as long as
// either component is unbroken: ML-KEM resists quantum attacks, and X25519
// guards against an undiscovered flaw in the newer lattice scheme.
//
// Every ciphertext is a self-describing envelope that records the suite and
// the recipient key ID. That lets a [Keyring] decrypt data sealed under old
// keys or old suites while new data uses the current key, so you can rotate
// keys or migrate algorithms without re-encrypting everything at once.
//
// Use it to protect data that must stay confidential for years
// ("harvest now, decrypt later"): stored secrets, backups, tokens, or payloads
// sent to a service that holds the private key.
package pqc

import (
	"bytes"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/binary"
	"errors"
	"fmt"
)

// Errors returned by this package. Decryption failures are reported as
// [ErrDecrypt] without detail so callers cannot be used as an oracle.
var (
	ErrDecrypt       = errors.New("pqc: decryption failed")
	ErrMalformed     = errors.New("pqc: malformed input")
	ErrUnknownKey    = errors.New("pqc: unknown key id")
	ErrSuiteMismatch = errors.New("pqc: suite does not match key")
	ErrInvalidKeyID  = errors.New("pqc: key id must be 1-255 bytes")
)

// Suite is an HPKE ciphersuite: a KEM, a KDF and an AEAD.
type Suite struct {
	kem  hpke.KEM
	kdf  hpke.KDF
	aead hpke.AEAD
}

// Predefined suites.
var (
	// HybridMLKEM768X25519 is the recommended default: ML-KEM-768 combined
	// with X25519, HKDF-SHA256 and AES-256-GCM.
	HybridMLKEM768X25519 = Suite{hpke.MLKEM768X25519(), hpke.HKDFSHA256(), hpke.AES256GCM()}

	// MLKEM1024 is pure post-quantum at the highest ML-KEM security level,
	// with HKDF-SHA384 and AES-256-GCM. Use it where policy (for example
	// CNSA 2.0) requires ML-KEM-1024.
	MLKEM1024 = Suite{hpke.MLKEM1024(), hpke.HKDFSHA384(), hpke.AES256GCM()}

	// ClassicalX25519 is NOT quantum safe. It exists so a Keyring can still
	// decrypt data produced before migrating to a post-quantum suite.
	ClassicalX25519 = Suite{hpke.DHKEM(ecdh.X25519()), hpke.HKDFSHA256(), hpke.AES256GCM()}
)

// String reports the suite's HPKE identifiers.
func (s Suite) String() string {
	return fmt.Sprintf("hpke(kem=0x%04x,kdf=0x%04x,aead=0x%04x)", s.kem.ID(), s.kdf.ID(), s.aead.ID())
}

func (s Suite) ids() [3]uint16 { return [3]uint16{s.kem.ID(), s.kdf.ID(), s.aead.ID()} }

func (s Suite) equal(o Suite) bool { return s.ids() == o.ids() }

func suiteFromIDs(kemID, kdfID, aeadID uint16) (Suite, error) {
	kem, err := hpke.NewKEM(kemID)
	if err != nil {
		return Suite{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	kdf, err := hpke.NewKDF(kdfID)
	if err != nil {
		return Suite{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	aead, err := hpke.NewAEAD(aeadID)
	if err != nil {
		return Suite{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return Suite{kem, kdf, aead}, nil
}

// Encrypter seals plaintext for a recipient. aad is authenticated but not
// encrypted; the same aad must be supplied to decrypt.
type Encrypter interface {
	Encrypt(plaintext, aad []byte) ([]byte, error)
}

// Decrypter opens envelopes produced by an [Encrypter].
type Decrypter interface {
	Decrypt(envelope, aad []byte) ([]byte, error)
}

// PublicKey encrypts data that only the matching [PrivateKey] can decrypt.
// It is safe to distribute and safe for concurrent use.
type PublicKey struct {
	id    string
	suite Suite
	pub   hpke.PublicKey
}

var _ Encrypter = (*PublicKey)(nil)

// ID returns the key identifier embedded in every envelope.
func (k *PublicKey) ID() string { return k.id }

// Suite returns the key's ciphersuite.
func (k *PublicKey) Suite() Suite { return k.suite }

// Encrypt seals plaintext into a self-describing envelope.
func (k *PublicKey) Encrypt(plaintext, aad []byte) ([]byte, error) {
	header := appendHeader(nil, k.suite, k.id)
	enc, sender, err := hpke.NewSender(k.pub, k.suite.kdf, k.suite.aead, header)
	if err != nil {
		return nil, fmt.Errorf("pqc: encrypt: %w", err)
	}
	ct, err := sender.Seal(aad, plaintext)
	if err != nil {
		return nil, fmt.Errorf("pqc: encrypt: %w", err)
	}
	out := make([]byte, 0, len(header)+2+len(enc)+len(ct))
	out = append(out, header...)
	out = binary.BigEndian.AppendUint16(out, uint16(len(enc)))
	out = append(out, enc...)
	return append(out, ct...), nil
}

// MarshalBinary encodes the public key, its ID and suite.
func (k *PublicKey) MarshalBinary() ([]byte, error) {
	return appendKey(nil, kindPublic, k.suite, k.id, k.pub.Bytes()), nil
}

// ParsePublicKey decodes a key produced by [PublicKey.MarshalBinary].
func ParsePublicKey(b []byte) (*PublicKey, error) {
	suite, id, raw, err := parseKey(b, kindPublic)
	if err != nil {
		return nil, err
	}
	pub, err := suite.kem.NewPublicKey(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return &PublicKey{id: id, suite: suite, pub: pub}, nil
}

// PrivateKey decrypts envelopes addressed to its ID. It is safe for
// concurrent use. Keep its serialized form secret.
type PrivateKey struct {
	public PublicKey
	priv   hpke.PrivateKey
}

var (
	_ Encrypter = (*PrivateKey)(nil)
	_ Decrypter = (*PrivateKey)(nil)
)

// GenerateKey creates a key pair for suite, labelled with id. The id is
// stored in clear in every envelope, so do not put secrets in it.
func GenerateKey(id string, suite Suite) (*PrivateKey, error) {
	if len(id) == 0 || len(id) > 255 {
		return nil, ErrInvalidKeyID
	}
	priv, err := suite.kem.GenerateKey()
	if err != nil {
		return nil, fmt.Errorf("pqc: generate key: %w", err)
	}
	return newPrivateKey(id, suite, priv), nil
}

func newPrivateKey(id string, suite Suite, priv hpke.PrivateKey) *PrivateKey {
	return &PrivateKey{
		public: PublicKey{id: id, suite: suite, pub: priv.PublicKey()},
		priv:   priv,
	}
}

// ID returns the key identifier.
func (k *PrivateKey) ID() string { return k.public.id }

// Public returns the public half of the key pair.
func (k *PrivateKey) Public() *PublicKey { return &k.public }

// Encrypt seals plaintext to this key's public half.
func (k *PrivateKey) Encrypt(plaintext, aad []byte) ([]byte, error) {
	return k.public.Encrypt(plaintext, aad)
}

// Decrypt opens an envelope addressed to this key.
func (k *PrivateKey) Decrypt(envelope, aad []byte) ([]byte, error) {
	e, err := parseEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	if e.keyID != k.public.id {
		return nil, ErrUnknownKey
	}
	return k.open(e, aad)
}

func (k *PrivateKey) open(e envelope, aad []byte) ([]byte, error) {
	// Refuse envelopes whose suite differs from the key's, so an attacker
	// cannot rewrite the header to downgrade the algorithm.
	if !e.suite.equal(k.public.suite) {
		return nil, ErrSuiteMismatch
	}
	r, err := hpke.NewRecipient(e.enc, k.priv, k.public.suite.kdf, k.public.suite.aead, e.header)
	if err != nil {
		return nil, ErrDecrypt
	}
	pt, err := r.Open(aad, e.ciphertext)
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

// MarshalBinary encodes the private key. The output is secret material.
func (k *PrivateKey) MarshalBinary() ([]byte, error) {
	raw, err := k.priv.Bytes()
	if err != nil {
		return nil, fmt.Errorf("pqc: marshal private key: %w", err)
	}
	return appendKey(nil, kindPrivate, k.public.suite, k.public.id, raw), nil
}

// ParsePrivateKey decodes a key produced by [PrivateKey.MarshalBinary].
func ParsePrivateKey(b []byte) (*PrivateKey, error) {
	suite, id, raw, err := parseKey(b, kindPrivate)
	if err != nil {
		return nil, err
	}
	priv, err := suite.kem.NewPrivateKey(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return newPrivateKey(id, suite, priv), nil
}

// Keyring holds a primary key for encryption plus older keys kept only for
// decryption. Build it once and share it; it is safe for concurrent use
// because it is immutable after construction.
type Keyring struct {
	primary *PrivateKey
	keys    map[string]*PrivateKey
}

var (
	_ Encrypter = (*Keyring)(nil)
	_ Decrypter = (*Keyring)(nil)
)

// NewKeyring returns a keyring that encrypts with primary and decrypts with
// primary or any of old. Key IDs must be unique.
func NewKeyring(primary *PrivateKey, old ...*PrivateKey) (*Keyring, error) {
	if primary == nil {
		return nil, errors.New("pqc: keyring needs a primary key")
	}
	keys := make(map[string]*PrivateKey, 1+len(old))
	for _, k := range append([]*PrivateKey{primary}, old...) {
		if _, dup := keys[k.ID()]; dup {
			return nil, fmt.Errorf("pqc: duplicate key id %q", k.ID())
		}
		keys[k.ID()] = k
	}
	return &Keyring{primary: primary, keys: keys}, nil
}

// Primary returns the key new envelopes are sealed to.
func (r *Keyring) Primary() *PrivateKey { return r.primary }

// Encrypt seals plaintext to the primary key.
func (r *Keyring) Encrypt(plaintext, aad []byte) ([]byte, error) {
	return r.primary.Encrypt(plaintext, aad)
}

// Decrypt opens an envelope with whichever key it names.
func (r *Keyring) Decrypt(envelope, aad []byte) ([]byte, error) {
	e, err := parseEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	k, ok := r.keys[e.keyID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownKey, e.keyID)
	}
	return k.open(e, aad)
}

// NeedsRotation reports whether envelope was sealed to a key other than the
// primary. Use it to re-encrypt stored data lazily on read.
func (r *Keyring) NeedsRotation(envelope []byte) (bool, error) {
	e, err := parseEnvelope(envelope)
	if err != nil {
		return false, err
	}
	return e.keyID != r.primary.ID(), nil
}

// Wire formats.
//
//	envelope: "PQE" v1 | kem u16 | kdf u16 | aead u16 | idLen u8 | id | encLen u16 | enc | ciphertext
//	key:      "PQK" v1 | kind u8 | kem u16 | kdf u16 | aead u16 | idLen u8 | id | raw key
//
// The envelope header (everything up to and including id) is the HPKE info
// parameter, so tampering with the suite or key ID fails decryption.
const version = 1

var (
	envelopeMagic = []byte("PQE")
	keyMagic      = []byte("PQK")
)

const (
	kindPublic  byte = 1
	kindPrivate byte = 2
)

func appendSuiteID(b []byte, s Suite, id string) []byte {
	for _, v := range s.ids() {
		b = binary.BigEndian.AppendUint16(b, v)
	}
	b = append(b, byte(len(id)))
	return append(b, id...)
}

func appendHeader(b []byte, s Suite, id string) []byte {
	b = append(b, envelopeMagic...)
	b = append(b, version)
	return appendSuiteID(b, s, id)
}

func appendKey(b []byte, kind byte, s Suite, id string, raw []byte) []byte {
	b = append(b, keyMagic...)
	b = append(b, version, kind)
	b = appendSuiteID(b, s, id)
	return append(b, raw...)
}

// readSuiteID parses "kem kdf aead idLen id" and returns the remainder.
func readSuiteID(b []byte) (Suite, string, []byte, error) {
	if len(b) < 7 {
		return Suite{}, "", nil, ErrMalformed
	}
	kem, kdf, aead := binary.BigEndian.Uint16(b), binary.BigEndian.Uint16(b[2:]), binary.BigEndian.Uint16(b[4:])
	n := int(b[6])
	b = b[7:]
	if n == 0 || len(b) < n {
		return Suite{}, "", nil, ErrMalformed
	}
	suite, err := suiteFromIDs(kem, kdf, aead)
	if err != nil {
		return Suite{}, "", nil, err
	}
	return suite, string(b[:n]), b[n:], nil
}

type envelope struct {
	header     []byte
	suite      Suite
	keyID      string
	enc        []byte
	ciphertext []byte
}

func parseEnvelope(b []byte) (envelope, error) {
	if len(b) < 4 || !bytes.Equal(b[:3], envelopeMagic) || b[3] != version {
		return envelope{}, ErrMalformed
	}
	suite, id, rest, err := readSuiteID(b[4:])
	if err != nil {
		return envelope{}, err
	}
	header := b[:len(b)-len(rest)]
	if len(rest) < 2 {
		return envelope{}, ErrMalformed
	}
	n := int(binary.BigEndian.Uint16(rest))
	rest = rest[2:]
	if len(rest) < n {
		return envelope{}, ErrMalformed
	}
	return envelope{header: header, suite: suite, keyID: id, enc: rest[:n], ciphertext: rest[n:]}, nil
}

func parseKey(b []byte, kind byte) (Suite, string, []byte, error) {
	if len(b) < 5 || !bytes.Equal(b[:3], keyMagic) || b[3] != version || b[4] != kind {
		return Suite{}, "", nil, ErrMalformed
	}
	return readSuiteID(b[5:])
}
