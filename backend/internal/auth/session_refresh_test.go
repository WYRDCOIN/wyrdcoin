package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestOAuthLoginUsesDiscordTokenOnlyToFetchProfile(t *testing.T) {
	var sawProfileRequest bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"temporary-access-token","refresh_token":"unused-refresh-token","token_type":"Bearer","expires_in":3600}`))
		case "/users/@me":
			sawProfileRequest = true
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

	service, err := NewOAuthServiceWithClient(&oauth2.Config{
		ClientID: "test-client", ClientSecret: "test-secret", RedirectURL: "http://localhost/callback",
		Endpoint: oauth2.Endpoint{AuthURL: server.URL + "/authorize", TokenURL: server.URL + "/token", AuthStyle: oauth2.AuthStyleInHeader},
	}, server.Client())
	if err != nil {
		t.Fatalf("NewOAuthServiceWithClient() error = %v", err)
	}
	service.userURL = server.URL + "/users/@me"
	store := NewMemorySessionStore()

	user, err := service.Login(context.Background(), store, "authorization-code", time.Hour)
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if !sawProfileRequest {
		t.Fatal("Discord profile endpoint was not called")
	}
	if user.DiscordID != "discord-login-user" {
		t.Errorf("DiscordID = %q, want discord-login-user", user.DiscordID)
	}
	if _, ok := store.Get(user.SessionToken); !ok {
		t.Error("application session was not created")
	}
	if _, ok := any(store).(interface {
		RefreshToken(string) (string, bool)
	}); ok {
		t.Error("session store should not implement Discord refresh-token storage")
	}
}
