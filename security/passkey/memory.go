package passkey

import (
	"context"
	"slices"
	"sync"
	"time"
)

// MemoryStore is a CredentialStore and a SessionStore for tests and local
// development. It loses everything on restart and is not shared by replicas.
type MemoryStore struct {
	mu          sync.Mutex
	credentials map[string]Credential
	sessions    map[string]memorySession
	nextSweep   time.Time
}

type memorySession struct {
	data    []byte
	expires time.Time
}

var (
	_ CredentialStore = (*MemoryStore)(nil)
	_ SessionStore    = (*MemoryStore)(nil)
)

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		credentials: make(map[string]Credential),
		sessions:    make(map[string]memorySession),
	}
}

// Credentials returns the user's passkeys, oldest first.
func (m *MemoryStore) Credentials(_ context.Context, userID []byte) ([]Credential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var found []Credential
	for _, c := range m.credentials {
		if string(c.UserID) == string(userID) {
			found = append(found, c)
		}
	}
	slices.SortFunc(found, func(a, b Credential) int { return a.CreatedAt.Compare(b.CreatedAt) })

	return found, nil
}

// CreateCredential implements CredentialStore.
func (m *MemoryStore) CreateCredential(_ context.Context, c Credential) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.credentials[string(c.ID)]; ok {
		return ErrCredentialExists
	}
	m.credentials[string(c.ID)] = c

	return nil
}

// UpdateCredential implements CredentialStore.
func (m *MemoryStore) UpdateCredential(_ context.Context, c Credential) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.credentials[string(c.ID)]; !ok {
		return ErrUnknownCredential
	}
	m.credentials[string(c.ID)] = c

	return nil
}

// SaveSession implements SessionStore.
func (m *MemoryStore) SaveSession(_ context.Context, token string, data []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	if now.After(m.nextSweep) {
		for k, s := range m.sessions {
			if now.After(s.expires) {
				delete(m.sessions, k)
			}
		}
		m.nextSweep = now.Add(time.Minute)
	}
	m.sessions[token] = memorySession{data: slices.Clone(data), expires: now.Add(ttl)}

	return nil
}

// TakeSession implements SessionStore.
func (m *MemoryStore) TakeSession(_ context.Context, token string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	s, ok := m.sessions[token]
	delete(m.sessions, token)
	if !ok || time.Now().After(s.expires) {
		return nil, ErrInvalidSession
	}

	return s.data, nil
}
