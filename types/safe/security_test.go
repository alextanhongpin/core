package safe_test

import (
	"testing"

	"github.com/alextanhongpin/core/types/safe"
)

// Regression: an unset secret verified signatures that anyone could create.
func TestVerifySignatureEmptySecret(t *testing.T) {
	data := []byte("data")
	for _, secret := range [][]byte{nil, {}} {
		if safe.VerifySignature(secret, data, safe.Signature(secret, data)) {
			t.Error("VerifySignature accepted an empty secret")
		}
		if safe.VerifySignatureString(secret, data, safe.SignatureString(secret, data)) {
			t.Error("VerifySignatureString accepted an empty secret")
		}
		if safe.VerifySignatureHex(secret, data, safe.SignatureHex(secret, data)) {
			t.Error("VerifySignatureHex accepted an empty secret")
		}
	}
}
