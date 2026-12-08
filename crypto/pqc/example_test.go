package pqc_test

import (
	"fmt"
	"log"

	"github.com/alextanhongpin/core/crypto/pqc"
)

// Encrypt with a distributable public key; decrypt with the private key.
func Example() {
	key, err := pqc.GenerateKey("2026-12", pqc.HybridMLKEM768X25519)
	if err != nil {
		log.Fatal(err)
	}

	// The public key can be serialized and handed to senders.
	pubBytes, _ := key.Public().MarshalBinary()
	pub, err := pqc.ParsePublicKey(pubBytes)
	if err != nil {
		log.Fatal(err)
	}

	// Bind the ciphertext to its context so it cannot be swapped onto
	// another record.
	aad := []byte("users/42/ssn")
	envelope, err := pub.Encrypt([]byte("123-45-6789"), aad)
	if err != nil {
		log.Fatal(err)
	}

	plaintext, err := key.Decrypt(envelope, aad)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(plaintext))
	// Output: 123-45-6789
}

// Migrate from a classical key to a hybrid post-quantum key without
// re-encrypting stored data up front.
func ExampleKeyring() {
	legacyKey, _ := pqc.GenerateKey("2025", pqc.ClassicalX25519)
	stored, _ := legacyKey.Encrypt([]byte("old record"), nil)

	newKey, _ := pqc.GenerateKey("2026", pqc.HybridMLKEM768X25519)
	ring, err := pqc.NewKeyring(newKey, legacyKey)
	if err != nil {
		log.Fatal(err)
	}

	// Depend on the interfaces, not the concrete key type.
	var (
		enc pqc.Encrypter = ring
		dec pqc.Decrypter = ring
	)

	plaintext, err := dec.Decrypt(stored, nil)
	if err != nil {
		log.Fatal(err)
	}
	if rotate, _ := ring.NeedsRotation(stored); rotate {
		stored, _ = enc.Encrypt(plaintext, nil) // re-seal under the hybrid key
	}

	rotate, _ := ring.NeedsRotation(stored)
	fmt.Printf("%s, needs rotation: %t\n", plaintext, rotate)
	// Output: old record, needs rotation: false
}
