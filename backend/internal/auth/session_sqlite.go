package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/wyrdcoin/backend/internal/db/migrations"
	"github.com/wyrdcoin/backend/internal/models"
)

// SQLiteSessionStore persists application sessions. Raw session tokens are
// never stored; only their SHA-256 hashes are kept in the database.
type SQLiteSessionStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewSQLiteSessionStore constructs a persistent session store and applies
// pending database migrations.
func NewSQLiteSessionStore(database *sql.DB) (*SQLiteSessionStore, error) {
	if database == nil {
		return nil, fmt.Errorf("database is required")
	}
	if err := migrations.Up(database); err != nil {
		return nil, fmt.Errorf("initialize session schema: %w", err)
	}
	return &SQLiteSessionStore{db: database, now: time.Now}, nil
}

// Create generates and persists a session until ttl expires.
func (s *SQLiteSessionStore) Create(user models.DiscordUser, ttl time.Duration) (models.DiscordUser, error) {
	if s == nil || s.db == nil {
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
	verified := 0
	if user.Verified {
		verified = 1
	}
	_, err := s.db.Exec(`INSERT INTO auth_sessions (token_hash, discord_id, username, verified, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		hashSessionToken(token), user.DiscordID, user.Username, verified, user.CreatedAt, expiresAt)
	if err != nil {
		return models.DiscordUser{}, fmt.Errorf("persist session: %w", err)
	}
	user.SessionToken = token
	user.TokenExpiry = expiresAt
	return user, nil
}

// Get retrieves a session only if it has not expired. Expired records are
// cleaned up as part of lookup.
func (s *SQLiteSessionStore) Get(token string) (models.DiscordUser, bool) {
	if s == nil || s.db == nil || strings.TrimSpace(token) == "" {
		return models.DiscordUser{}, false
	}
	var user models.DiscordUser
	var verified int
	var expiresAt time.Time
	err := s.db.QueryRow(`SELECT discord_id, username, verified, created_at, expires_at FROM auth_sessions WHERE token_hash = ?`, hashSessionToken(token)).Scan(
		&user.DiscordID, &user.Username, &verified, &user.CreatedAt, &expiresAt)
	if err != nil {
		return models.DiscordUser{}, false
	}
	if !s.now().Before(expiresAt) {
		_, _ = s.db.Exec(`DELETE FROM auth_sessions WHERE token_hash = ?`, hashSessionToken(token))
		return models.DiscordUser{}, false
	}
	user.Verified = verified != 0
	user.SessionToken = token
	user.TokenExpiry = expiresAt
	return user, true
}

// Delete invalidates a session and reports whether a row was removed.
func (s *SQLiteSessionStore) Delete(token string) bool {
	if s == nil || s.db == nil || strings.TrimSpace(token) == "" {
		return false
	}
	result, err := s.db.Exec(`DELETE FROM auth_sessions WHERE token_hash = ?`, hashSessionToken(token))
	if err != nil {
		return false
	}
	count, err := result.RowsAffected()
	return err == nil && count > 0
}

// DeleteExpired removes all sessions whose application-session expiry has passed.
func (s *SQLiteSessionStore) DeleteExpired() (int, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("session store is not initialized")
	}
	result, err := s.db.Exec(`DELETE FROM auth_sessions WHERE expires_at <= ?`, s.now())
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count expired sessions: %w", err)
	}
	return int(count), nil
}

func hashSessionToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}
