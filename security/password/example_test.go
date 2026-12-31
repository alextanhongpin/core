package password_test

import (
	"context"
	"fmt"
	"log"

	"github.com/alextanhongpin/core/security/password"
)

func Example() {
	ctx := context.Background()
	hasher, err := password.NewArgon2id(password.DefaultParams())
	if err != nil {
		log.Fatal(err)
	}

	// Sign up: store the hash.
	stored, err := hasher.Hash(ctx, "correct horse battery staple")
	if err != nil {
		log.Fatal(err)
	}

	// Log in.
	fmt.Println(hasher.Verify(ctx, stored, "correct horse battery staple"))
	fmt.Println(hasher.Verify(ctx, stored, "guess"))
	fmt.Println(hasher.NeedsRehash(stored))
	// Output:
	// <nil>
	// password: mismatch
	// false
}
