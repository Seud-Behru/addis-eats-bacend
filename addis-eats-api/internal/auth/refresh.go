package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// RefreshToken is what we remember about an issued refresh token.
type RefreshToken struct {
	UserID    string
	ExpiresAt time.Time
}

// RefreshStore keeps refresh tokens HASHED: the store is not a safe place for
// credentials. The map key is the hash; the raw token exists only in the
// response to the client. A mutex guards it, exactly like the order store.
type RefreshStore struct {
	mu     sync.Mutex
	byHash map[string]RefreshToken
}

func NewRefreshStore() *RefreshStore {
	return &RefreshStore{byHash: make(map[string]RefreshToken)}
}

// hashToken: SHA-256 is fine HERE (unlike for passwords) because the token is
// 256 bits of randomness, so there is nothing to guess.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Issue creates an opaque random token ("rt_" + 64 hex characters).
func (s *RefreshStore) Issue(userID string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	raw := "rt_" + hex.EncodeToString(b)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.byHash[hashToken(raw)] = RefreshToken{
		UserID:    userID,
		ExpiresAt: time.Now().Add(RefreshTTL),
	}
	return raw, nil
}

// Consume looks a token up AND deletes it in one locked step: ROTATION.
// The slide shows Lookup followed by Delete; doing both under one lock means two
// simultaneous requests cannot both spend the same token.
func (s *RefreshStore) Consume(raw string) (RefreshToken, error) {
	key := hashToken(raw)

	s.mu.Lock()
	defer s.mu.Unlock()

	rt, ok := s.byHash[key]
	if !ok {
		return RefreshToken{}, ErrInvalidToken // unknown, or already used
	}
	delete(s.byHash, key) // single use, whether or not it had expired

	if time.Now().After(rt.ExpiresAt) {
		return RefreshToken{}, ErrInvalidToken
	}
	return rt, nil
}
