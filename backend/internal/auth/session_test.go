package auth

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/wyrdcoin/backend/internal/models"
)

func TestMemorySessionStoreCreateGetDelete(t *testing.T) {
	store := NewMemorySessionStore()
	user, err := store.Create(models.DiscordUser{DiscordID: "discord-1", Username: "tester"}, time.Minute)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if user.SessionToken == "" || user.TokenExpiry.IsZero() {
		t.Fatalf("created user session fields = %+v, want token and expiry", user)
	}
	if len(user.SessionToken) < 40 {
		t.Errorf("session token length = %d, want at least 40 URL-safe characters", len(user.SessionToken))
	}
	got, ok := store.Get(user.SessionToken)
	if !ok || got.DiscordID != user.DiscordID {
		t.Fatalf("Get() = (%+v, %v), want created user", got, ok)
	}
	if !Logout(store, user.SessionToken) {
		t.Fatal("Logout() = false, want true")
	}
	if _, ok := store.Get(user.SessionToken); ok {
		t.Error("Get() found logged-out session")
	}
	if Logout(store, user.SessionToken) {
		t.Error("second Logout() = true, want false")
	}
}

func TestMemorySessionStoreExpiration(t *testing.T) {
	store := NewMemorySessionStore()
	now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	user, err := store.Create(models.DiscordUser{DiscordID: "discord-1"}, time.Second)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	now = now.Add(time.Second)
	if _, ok := store.Get(user.SessionToken); ok {
		t.Error("Get() found expired session")
	}
	if len(store.sessions) != 0 {
		t.Errorf("expired session remains stored; count = %d", len(store.sessions))
	}
	if deleted, err := store.DeleteExpired(); err != nil || deleted != 0 {
		t.Errorf("DeleteExpired() = (%d, %v), want (0, nil) after lazy removal", deleted, err)
	}
}

func TestSQLiteSessionStorePersistsHashedSessionTokens(t *testing.T) {
	store, database := newSQLiteSessionStore(t)
	user, err := store.Create(models.DiscordUser{
		DiscordID: "discord-1", Username: "tester", Verified: true,
	}, time.Minute)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	var storedHash string
	if err := database.QueryRow(`SELECT token_hash FROM auth_sessions`).Scan(&storedHash); err != nil {
		t.Fatalf("query stored session: %v", err)
	}
	if storedHash == user.SessionToken {
		t.Error("database stores the raw session token")
	}

	if got, ok := store.Get(user.SessionToken); !ok || got.DiscordID != user.DiscordID || !got.Verified {
		t.Errorf("Get() = (%+v, %v), want stored Discord user", got, ok)
	}

	if !store.Delete(user.SessionToken) {
		t.Error("Delete() = false, want true")
	}
	if _, ok := store.Get(user.SessionToken); ok {
		t.Error("Get() found deleted session")
	}
}

func TestSQLiteSessionStoreExpiryCleanup(t *testing.T) {
	store, database := newSQLiteSessionStore(t)
	now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	user, err := store.Create(models.DiscordUser{DiscordID: "discord-1"}, time.Second)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	now = now.Add(time.Second)
	if _, ok := store.Get(user.SessionToken); ok {
		t.Error("Get() found expired session")
	}
	if _, err := store.Create(models.DiscordUser{DiscordID: "discord-2"}, time.Second); err != nil {
		t.Fatalf("Create() second session error = %v", err)
	}
	now = now.Add(time.Second)
	deleted, err := store.DeleteExpired()
	if err != nil || deleted != 1 {
		t.Errorf("DeleteExpired() = (%d, %v), want (1, nil)", deleted, err)
	}
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM auth_sessions`).Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 0 {
		t.Errorf("stored session count = %d, want 0", count)
	}
}

func newSQLiteSessionStore(t *testing.T) (*SQLiteSessionStore, *sql.DB) {
	t.Helper()
	database := openSessionTestDatabase(t)
	store, err := NewSQLiteSessionStore(database)
	if err != nil {
		t.Fatalf("NewSQLiteSessionStore() error = %v", err)
	}
	return store, database
}

func openSessionTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatalf("open session database: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func TestMemorySessionStoreRejectsInvalidInput(t *testing.T) {
	store := NewMemorySessionStore()
	for _, tc := range []struct {
		name string
		user models.DiscordUser
		ttl  time.Duration
	}{
		{name: "missing user ID", user: models.DiscordUser{}, ttl: time.Minute},
		{name: "zero lifetime", user: models.DiscordUser{DiscordID: "id"}, ttl: 0},
		{name: "negative lifetime", user: models.DiscordUser{DiscordID: "id"}, ttl: -time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.Create(tc.user, tc.ttl); err == nil {
				t.Fatal("Create() error = nil, want error")
			}
		})
	}
	if _, ok := store.Get(""); ok {
		t.Error("Get(empty token) = true, want false")
	}
	if Logout(nil, "token") {
		t.Error("Logout(nil store) = true, want false")
	}
}
