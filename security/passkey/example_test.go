package passkey_test

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/alextanhongpin/core/security/passkey"
)

func ExampleNewHandler() {
	store := passkey.NewMemoryStore() // use a database in production
	service, err := passkey.New(passkey.Config{
		RPID:        "example.com",
		RPName:      "Example",
		Origins:     []string{"https://app.example.com"},
		Credentials: store,
		Sessions:    store,
	})
	if err != nil {
		log.Fatal(err)
	}

	handler, err := passkey.NewHandler(passkey.HandlerConfig{
		Service: service,
		CurrentUser: func(r *http.Request) (passkey.User, error) {
			// Read your own session here.
			return passkey.User{}, passkey.ErrUnauthenticated
		},
		OnLogin: func(w http.ResponseWriter, r *http.Request, c *passkey.Credential) error {
			// Start your own session for c.UserID here.
			return json.NewEncoder(w).Encode(map[string]string{"token": "..."})
		},
		OnError: func(r *http.Request, err error) { log.Print(err) },
	})
	if err != nil {
		log.Fatal(err)
	}

	http.Handle("/auth/passkeys/", http.StripPrefix("/auth/passkeys", handler))
}
