package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"golang.org/x/oauth2"
)

func TestOAuthAuthorizationURL(t *testing.T) {
	service := testOAuthService(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	got, err := service.AuthorizationURL("csrf-state")
	if err != nil {
		t.Fatalf("AuthorizationURL() error = %v", err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	if parsed.Query().Get("state") != "csrf-state" {
		t.Errorf("state = %q, want csrf-state", parsed.Query().Get("state"))
	}
	if parsed.Query().Get("client_id") != "test-client" {
		t.Errorf("client_id = %q, want test-client", parsed.Query().Get("client_id"))
	}
	if _, err := service.AuthorizationURL(" "); err == nil {
		t.Fatal("AuthorizationURL(empty state) error = nil, want error")
	}
}

func TestOAuthCompleteLogin(t *testing.T) {
	profileRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if r.Method != http.MethodPost {
				t.Errorf("token method = %s, want POST", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse token form: %v", err)
			}
			if r.Form.Get("code") != "auth-code" {
				t.Errorf("token code = %q, want auth-code", r.Form.Get("code"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"access-token","token_type":"Bearer","refresh_token":"refresh-token","expires_in":3600}`))
		case "/users/@me":
			profileRequested = true
			if got := r.Header.Get("Authorization"); got != "Bearer access-token" {
				t.Errorf("Authorization = %q, want Bearer access-token", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "discord-123", "username": "tester", "verified": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, err := NewOAuthServiceWithClient(&oauth2.Config{
		ClientID:     "test-client",
		ClientSecret: "test-secret",
		RedirectURL:  "http://localhost/callback",
		Endpoint: oauth2.Endpoint{
			AuthURL:   server.URL + "/authorize",
			TokenURL:  server.URL + "/token",
			AuthStyle: oauth2.AuthStyleInHeader,
		},
	}, server.Client())
	if err != nil {
		t.Fatalf("NewOAuthServiceWithClient() error = %v", err)
	}
	service.userURL = server.URL + "/users/@me"

	user, token, err := service.CompleteLogin(context.Background(), "auth-code")
	if err != nil {
		t.Fatalf("CompleteLogin() error = %v", err)
	}
	if token.AccessToken != "access-token" {
		t.Errorf("access token = %q, want access-token", token.AccessToken)
	}

	if user.DiscordID != "discord-123" || user.Username != "tester" || !user.Verified {
		t.Errorf("profile = %+v, want expected Discord profile", user)
	}
	if !profileRequested {
		t.Error("Discord profile endpoint was not called")
	}
}

func TestOAuthFetchUserRejectsBadResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{}`},
		{name: "invalid JSON", status: http.StatusOK, body: `not-json`},
		{name: "missing ID", status: http.StatusOK, body: `{"username":"tester"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			service, err := NewOAuthServiceWithClient(&oauth2.Config{
				ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/callback",
				Endpoint: oauth2.Endpoint{AuthURL: server.URL + "/auth", TokenURL: server.URL + "/token"},
			}, server.Client())
			if err != nil {
				t.Fatalf("NewOAuthServiceWithClient() error = %v", err)
			}
			service.userURL = server.URL + "/users/@me"
			if _, err := service.FetchUser(context.Background(), &oauth2.Token{AccessToken: "valid", TokenType: "Bearer"}); err == nil {
				t.Fatal("FetchUser() error = nil, want error")
			}
		})
	}
}

func TestOAuthRejectsEmptyCodeAndInvalidToken(t *testing.T) {
	service := testOAuthService(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	if _, err := service.Exchange(context.Background(), " "); err == nil {
		t.Error("Exchange(empty code) error = nil, want error")
	}
	if _, err := service.FetchUser(context.Background(), nil); err == nil {
		t.Error("FetchUser(nil token) error = nil, want error")
	}
}

func TestOAuthServiceConstructor(t *testing.T) {
	if _, err := NewOAuthServiceWithClient(nil, nil); err == nil {
		t.Fatal("NewOAuthServiceWithClient(nil) error = nil, want error")
	}
	if _, err := NewOAuthServiceWithClient(&oauth2.Config{}, nil); err == nil {
		t.Fatal("NewOAuthServiceWithClient(empty config) error = nil, want error")
	}
}

func testOAuthService(t *testing.T, handler http.Handler) *OAuthService {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	service, err := NewOAuthServiceWithClient(&oauth2.Config{
		ClientID:     "test-client",
		ClientSecret: "test-secret",
		RedirectURL:  "http://localhost/callback",
		Scopes:       []string{"identify"},
		Endpoint: oauth2.Endpoint{
			AuthURL:   server.URL + "/authorize",
			TokenURL:  server.URL + "/token",
			AuthStyle: oauth2.AuthStyleInHeader,
		},
	}, server.Client())
	if err != nil {
		t.Fatalf("NewOAuthServiceWithClient() error = %v", err)
	}
	service.userURL = server.URL + "/users/@me"
	return service
}
