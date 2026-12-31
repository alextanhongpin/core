package password_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/security/password"
	"golang.org/x/crypto/bcrypt"
)

// cheap keeps the tests fast.
var cheap = password.Params{Memory: 64, Time: 1, Threads: 1}

func newHasher(t testing.TB, p password.Params) *password.Hasher {
	t.Helper()
	h, err := password.New(p)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got error %v, want %v", err, want)
	}
}

func TestHashAndVerify(t *testing.T) {
	h := newHasher(t, password.DefaultParams())
	a, err := h.Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("hash = %s", a)
	}
	if err := h.Verify(a, "correct horse"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.Verify(a, "correct horse "), password.ErrMismatch)
	wantErr(t, h.Verify(a, ""), password.ErrMismatch)

	b, _ := h.Hash("correct horse")
	if a == b {
		t.Fatal("the salt is not random")
	}
}

// The hash is from the test suite of the reference implementation in C:
// https://github.com/P-H-C/phc-winner-argon2/blob/master/src/test.c
func TestReferenceHash(t *testing.T) {
	const stored = "$argon2id$v=19$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	h := newHasher(t, cheap)
	if err := h.Verify(stored, "password"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.Verify(stored, "Password"), password.ErrMismatch)
}

func TestLongPassword(t *testing.T) {
	h := newHasher(t, cheap)
	long := strings.Repeat("x", 100)
	stored, err := h.Hash(long + "a")
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.Verify(stored, long+"b"), password.ErrMismatch)
}

func TestEmptyPassword(t *testing.T) {
	_, err := newHasher(t, cheap).Hash("")
	wantErr(t, err, password.ErrEmpty)
}

func TestMissingHash(t *testing.T) {
	wantErr(t, newHasher(t, cheap).Verify("", "password"), password.ErrMismatch)
}

func TestNeedsRehash(t *testing.T) {
	old := newHasher(t, cheap)
	stored, _ := old.Hash("password")
	if old.NeedsRehash(stored) {
		t.Error("a current hash needs a rehash")
	}

	stronger := cheap
	stronger.Time++
	next := newHasher(t, stronger)
	if err := next.Verify(stored, "password"); err != nil {
		t.Fatalf("old hash no longer verifies: %v", err)
	}
	if !next.NeedsRehash(stored) {
		t.Error("an old hash does not need a rehash")
	}
}

func TestBcrypt(t *testing.T) {
	h := newHasher(t, cheap)
	b, err := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	stored := string(b)
	if err := h.Verify(stored, "password"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.Verify(stored, "wrong"), password.ErrMismatch)
	wantErr(t, h.Verify("$2a$10$short", "password"), password.ErrInvalidHash)
	if !h.NeedsRehash(stored) {
		t.Error("a bcrypt hash does not need a rehash")
	}
}

func TestInvalidHash(t *testing.T) {
	const salt, key = "c29tZXNhbHQ", "CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	h := newHasher(t, cheap)
	for name, stored := range map[string]string{
		"plain text":     "password",
		"argon2i":        "$argon2i$v=19$m=64,t=1,p=1$" + salt + "$" + key,
		"old version":    "$argon2id$v=16$m=64,t=1,p=1$" + salt + "$" + key,
		"no time":        "$argon2id$v=19$m=64,t=0,p=1$" + salt + "$" + key,
		"no threads":     "$argon2id$v=19$m=64,t=1,p=0$" + salt + "$" + key,
		"huge memory":    "$argon2id$v=19$m=4294967295,t=1,p=1$" + salt + "$" + key,
		"huge time":      "$argon2id$v=19$m=64,t=4294967295,p=1$" + salt + "$" + key,
		"overflow":       "$argon2id$v=19$m=64,t=1,p=257$" + salt + "$" + key,
		"trailing text":  "$argon2id$v=19$m=64,t=1,p=1,x=1$" + salt + "$" + key,
		"empty key":      "$argon2id$v=19$m=64,t=1,p=1$" + salt + "$",
		"short key":      "$argon2id$v=19$m=64,t=1,p=1$" + salt + "$CTFh",
		"not base64":     "$argon2id$v=19$m=64,t=1,p=1$" + salt + "$!!!",
		"missing fields": "$argon2id$v=19$m=64,t=1,p=1$" + salt,
	} {
		t.Run(name, func(t *testing.T) {
			err := h.Verify(stored, "password")
			wantErr(t, err, password.ErrInvalidHash)
			if strings.Contains(err.Error(), key) {
				t.Error("the error contains the hash")
			}
			if !h.NeedsRehash(stored) {
				t.Error("an invalid hash does not need a rehash")
			}
		})
	}
}

func TestInvalidParams(t *testing.T) {
	for _, p := range []password.Params{
		{},
		{Memory: 64, Time: 0, Threads: 1},
		{Memory: 64, Time: 1, Threads: 0},
		{Memory: 8, Time: 1, Threads: 4},
		{Memory: 1<<20 + 1, Time: 1, Threads: 1},
	} {
		if _, err := password.New(p); err == nil {
			t.Errorf("%+v was accepted", p)
		}
	}
}

func BenchmarkHash(b *testing.B) {
	h := newHasher(b, password.DefaultParams())
	for b.Loop() {
		if _, err := h.Hash("correct horse"); err != nil {
			b.Fatal(err)
		}
	}
}
