package token_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/security/token"
)

func TestToken(t *testing.T) {
	keys := token.MustKind("acme_key")
	tok, hash := keys.New()
	if !strings.HasPrefix(tok, "acme_key_") || len(tok) != len("acme_key_")+26 || len(hash) != 64 {
		t.Fatalf("token %q, hash %q", tok, hash)
	}
	if got, err := keys.Hash(tok); err != nil || got != hash {
		t.Fatalf("got %q, %v, want %q", got, err, hash)
	}
	if other, _ := keys.New(); other == tok {
		t.Fatal("tokens repeat")
	}
}

func TestInvalidToken(t *testing.T) {
	keys := token.MustKind("acme")
	tok, _ := keys.New()
	reset, _ := token.MustKind("reset").New()
	live, _ := token.MustKind("acme_key").New()
	for name, input := range map[string]string{
		"empty": "", "prefix only": "acme_", "other kind": reset, "longer prefix": live,
		"no prefix": strings.TrimPrefix(tok, "acme_"), "too short": tok[:len(tok)-1],
		"too long": tok + "A", "newline": tok + "\n", "lowercase": strings.ToLower(tok),
	} {
		if _, err := keys.Hash(input); !errors.Is(err, token.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestInvalidPrefix(t *testing.T) {
	for _, p := range []string{"", "SK", "acme_", "_sk", "a__b", "a b", strings.Repeat("a", 33)} {
		if _, err := token.NewKind(p); err == nil {
			t.Errorf("prefix %q was accepted", p)
		}
	}
}

func TestZeroKind(t *testing.T) {
	var k token.Kind
	if _, err := k.Hash("_AAAAAAAAAAAAAAAAAAAAAAAAAA"); !errors.Is(err, token.ErrInvalid) {
		t.Errorf("got %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("New did not panic")
		}
	}()
	k.New()
}
