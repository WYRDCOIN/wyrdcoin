package auth

import (
	"testing"
	"time"

	"github.com/wrydcoin/backend/internal/models"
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
