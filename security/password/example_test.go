package password_test

import (
	"fmt"
	"log"

	"github.com/alextanhongpin/core/security/password"
)

func Example() {
	hasher, err := password.New(password.DefaultParams())
	if err != nil {
		log.Fatal(err)
	}

	// Sign up: store the hash.
	stored, err := hasher.Hash("correct horse battery staple")
	if err != nil {
		log.Fatal(err)
	}

	// Log in.
	fmt.Println(hasher.Verify(stored, "correct horse battery staple"))
	fmt.Println(hasher.Verify(stored, "guess"))
	fmt.Println(hasher.NeedsRehash(stored))
	// Output:
	// <nil>
	// password: mismatch
	// false
}
