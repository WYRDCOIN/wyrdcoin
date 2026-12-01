package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/wrydcoin/backend/internal/models"
)

const sessionTokenBytes = 32

// SessionStore defines storage operations for authenticated application sessions.
type SessionStore interface {
	Create(user models.DiscordUser, ttl time.Duration) (models.DiscordUser, error)
	Get(token string) (models.DiscordUser, bool)
	Delete(token string) bool
}

type sessionEntry struct {
	user      models.DiscordUser
	expiresAt time.Time
}

// MemorySessionStore stores sessions in process memory. Sessions are lost when
// the process exits; deployments needing persistence should use a database store.
type MemorySessionStore struct {
	mu       sync.RWMutex
	sessions map[string]sessionEntry
	now      func() time.Time
}

// NewMemorySessionStore creates an empty in-memory session store.
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{sessions: make(map[string]sessionEntry), now: time.Now}
}

// Create generates a cryptographically random session token and stores user until ttl.
func (s *MemorySessionStore) Create(user models.DiscordUser, ttl time.Duration) (models.DiscordUser, error) {
	if s == nil {
		return models.DiscordUser{}, fmt.Errorf("session store is not initialized")
	}
	if strings.TrimSpace(user.DiscordID) == "" {
		return models.DiscordUser{}, fmt.Errorf("Discord user ID is required")
	}
	if ttl <= 0 {
		return models.DiscordUser{}, fmt.Errorf("session lifetime must be positive")
	}
	tokenBytes := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(tokenBytes); err != nil {
		return models.DiscordUser{}, fmt.Errorf("generate session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	expiresAt := s.now().Add(ttl)
	user.SessionToken = token
	user.TokenExpiry = expiresAt

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions == nil {
		s.sessions = make(map[string]sessionEntry)
	}
	s.sessions[token] = sessionEntry{user: user, expiresAt: expiresAt}
	return user, nil
}

// Get returns a session only if it exists and has not expired.
func (s *MemorySessionStore) Get(token string) (models.DiscordUser, bool) {
	if s == nil || strings.TrimSpace(token) == "" {
		return models.DiscordUser{}, false
	}
	s.mu.RLock()
	entry, ok := s.sessions[token]
	s.mu.RUnlock()
	if !ok {
		return models.DiscordUser{}, false
	}
	if !s.now().Before(entry.expiresAt) {
		s.Delete(token)
		return models.DiscordUser{}, false
	}
	return entry.user, true
}

// Delete invalidates a session and reports whether it existed.
func (s *MemorySessionStore) Delete(token string) bool {
	if s == nil || strings.TrimSpace(token) == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[token]; !ok {
		return false
	}
	delete(s.sessions, token)
	return true
}

// DeleteExpired removes expired entries from an in-memory session store.
func (s *MemorySessionStore) DeleteExpired() (int, error) {
	if s == nil {
		return 0, fmt.Errorf("session store is not initialized")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted := 0
	for token, entry := range s.sessions {
		if !now.Before(entry.expiresAt) {
			delete(s.sessions, token)
			deleted++
		}
	}
	return deleted, nil
}

// Login exchanges a callback code, fetches the Discord profile, and stores a
// WYRDCOIN application session. Discord OAuth tokens are not retained.
func (s *OAuthService) Login(ctx context.Context, store SessionStore, code string, ttl time.Duration) (models.DiscordUser, error) {
	if store == nil {
		return models.DiscordUser{}, fmt.Errorf("session store is required")
	}
	user, _, err := s.CompleteLogin(ctx, code)
	if err != nil {
		return models.DiscordUser{}, err
	}
	return store.Create(user, ttl)
}

// Logout invalidates the session identified by token.
func Logout(store SessionStore, token string) bool {
	if store == nil {
		return false
	}
	return store.Delete(token)
}
