package auth

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/oauth2"

	"github.com/wyrdcoin/backend/internal/db/migrations"
	"github.com/wyrdcoin/backend/internal/db/repositories"
	"github.com/wyrdcoin/backend/internal/services"
)

func TestOAuthLoginResolvesSamePersistentUserAcrossLogins(t *testing.T) {
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "oauth-users.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Up(database); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	repository, err := repositories.NewUserRepository(database)
	if err != nil {
		t.Fatalf("create user repository: %v", err)
	}
	userService, err := services.NewUserService(repository)
	if err != nil {
		t.Fatalf("create user service: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"temporary-access-token","token_type":"Bearer","expires_in":3600}`))
		case "/users/@me":
			if got := r.Header.Get("Authorization"); got != "Bearer temporary-access-token" {
				t.Errorf("Authorization = %q, want bearer access token", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"discord-login-user","username":"tester"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oauthService, err := NewOAuthServiceWithClient(&oauth2.Config{
		ClientID: "test-client", ClientSecret: "test-secret", RedirectURL: "http://localhost/auth/callback",
		Endpoint: oauth2.Endpoint{AuthURL: server.URL + "/authorize", TokenURL: server.URL + "/token", AuthStyle: oauth2.AuthStyleInHeader},
	}, server.Client())
	if err != nil {
		t.Fatalf("NewOAuthServiceWithClient() error = %v", err)
	}
	oauthService.userURL = server.URL + "/users/@me"
	sessions := NewMemorySessionStore()

	var firstUserID int64
	for i := 0; i < 2; i++ {
		login, err := oauthService.Login(context.Background(), sessions, "authorization-code", time.Hour, userService)
		if err != nil {
			t.Fatalf("Login(%d) error = %v", i+1, err)
		}
		if _, ok := sessions.Get(login.SessionToken); !ok {
			t.Fatalf("Login(%d) did not create a valid session", i+1)
		}
		storedUser, err := userService.GetUserByDiscordID(context.Background(), login.DiscordID)
		if err != nil {
			t.Fatalf("GetUserByDiscordID() after login %d: %v", i+1, err)
		}
		if i == 0 {
			firstUserID = storedUser.ID
		} else if storedUser.ID != firstUserID {
			t.Errorf("second login resolved user ID %d, want same ID %d", storedUser.ID, firstUserID)
		}
	}

	var userCount int
	if err := database.QueryRow(`SELECT COUNT(*) FROM users WHERE discord_id = ?`, "discord-login-user").Scan(&userCount); err != nil {
		t.Fatalf("count persisted Discord users: %v", err)
	}
	if userCount != 1 {
		t.Errorf("persisted user count = %d, want 1", userCount)
	}
}
