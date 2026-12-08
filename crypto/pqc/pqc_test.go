package pqc_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/alextanhongpin/core/crypto/pqc"
)

var suites = map[string]pqc.Suite{
	"hybrid":    pqc.HybridMLKEM768X25519,
	"mlkem1024": pqc.MLKEM1024,
	"classical": pqc.ClassicalX25519,
}

func mustKey(t *testing.T, id string, s pqc.Suite) *pqc.PrivateKey {
	t.Helper()
	k, err := pqc.GenerateKey(id, s)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRoundTrip(t *testing.T) {
	for name, s := range suites {
		t.Run(name, func(t *testing.T) {
			k := mustKey(t, "k1", s)
			msg, aad := []byte("attack at dawn"), []byte("user:42")

			env, err := k.Public().Encrypt(msg, aad)
			if err != nil {
				t.Fatal(err)
			}
			got, err := k.Decrypt(env, aad)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, msg) {
				t.Fatalf("got %q, want %q", got, msg)
			}

			// Each encryption uses a fresh encapsulation.
			env2, _ := k.Encrypt(msg, aad)
			if bytes.Equal(env, env2) {
				t.Fatal("envelopes must differ")
			}
		})
	}
}

func TestDecryptRejectsTampering(t *testing.T) {
	k := mustKey(t, "k1", pqc.HybridMLKEM768X25519)
	env, err := k.Encrypt([]byte("secret"), []byte("aad"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := k.Decrypt(env, []byte("other")); !errors.Is(err, pqc.ErrDecrypt) {
		t.Errorf("wrong aad: got %v, want ErrDecrypt", err)
	}

	for _, i := range []int{len(env) - 1, len(env) / 2} {
		bad := bytes.Clone(env)
		bad[i] ^= 1
		if _, err := k.Decrypt(bad, []byte("aad")); err == nil {
			t.Errorf("flipped byte %d: decrypt succeeded", i)
		}
	}

	if _, err := k.Decrypt(env[:10], []byte("aad")); !errors.Is(err, pqc.ErrMalformed) {
		t.Errorf("truncated: got %v, want ErrMalformed", err)
	}
}

func TestDecryptRejectsSuiteDowngrade(t *testing.T) {
	// The same key ID under a weaker suite must not be accepted.
	strong := mustKey(t, "k1", pqc.HybridMLKEM768X25519)
	weak := mustKey(t, "k1", pqc.ClassicalX25519)

	env, err := weak.Encrypt([]byte("x"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strong.Decrypt(env, nil); !errors.Is(err, pqc.ErrSuiteMismatch) {
		t.Fatalf("got %v, want ErrSuiteMismatch", err)
	}
}

func TestKeySerialization(t *testing.T) {
	k := mustKey(t, "k1", pqc.HybridMLKEM768X25519)

	pubBytes, _ := k.Public().MarshalBinary()
	pub, err := pqc.ParsePublicKey(pubBytes)
	if err != nil {
		t.Fatal(err)
	}
	privBytes, err := k.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	priv, err := pqc.ParsePrivateKey(privBytes)
	if err != nil {
		t.Fatal(err)
	}

	env, err := pub.Encrypt([]byte("hello"), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := priv.Decrypt(env, nil)
	if err != nil || string(got) != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}

	if _, err := pqc.ParsePrivateKey(pubBytes); !errors.Is(err, pqc.ErrMalformed) {
		t.Errorf("public bytes as private: got %v, want ErrMalformed", err)
	}
}

func TestKeyringRotation(t *testing.T) {
	old := mustKey(t, "2025", pqc.ClassicalX25519)
	cur := mustKey(t, "2026", pqc.HybridMLKEM768X25519)

	legacy, _ := old.Encrypt([]byte("legacy"), nil)

	ring, err := pqc.NewKeyring(cur, old)
	if err != nil {
		t.Fatal(err)
	}

	got, err := ring.Decrypt(legacy, nil)
	if err != nil || string(got) != "legacy" {
		t.Fatalf("legacy decrypt: %q, %v", got, err)
	}
	if rotate, _ := ring.NeedsRotation(legacy); !rotate {
		t.Error("legacy envelope should need rotation")
	}

	fresh, _ := ring.Encrypt([]byte("fresh"), nil)
	if rotate, _ := ring.NeedsRotation(fresh); rotate {
		t.Error("fresh envelope should not need rotation")
	}

	stranger := mustKey(t, "other", pqc.HybridMLKEM768X25519)
	env, _ := stranger.Encrypt([]byte("x"), nil)
	if _, err := ring.Decrypt(env, nil); !errors.Is(err, pqc.ErrUnknownKey) {
		t.Errorf("got %v, want ErrUnknownKey", err)
	}

	if _, err := pqc.NewKeyring(cur, cur); err == nil {
		t.Error("duplicate key id should fail")
	}
}

func TestGenerateKeyValidatesID(t *testing.T) {
	for _, id := range []string{"", string(make([]byte, 256))} {
		if _, err := pqc.GenerateKey(id, pqc.HybridMLKEM768X25519); !errors.Is(err, pqc.ErrInvalidKeyID) {
			t.Errorf("id len %d: got %v, want ErrInvalidKeyID", len(id), err)
		}
	}
}
