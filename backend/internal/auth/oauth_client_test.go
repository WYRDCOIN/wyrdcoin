package auth

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/wrydcoin/backend/internal/config"
)

func TestOAuthConfig(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Discord.ClientID = "client-id"
	cfg.Discord.ClientSecret = "client-secret"
	cfg.Discord.RedirectURI = "https://example.test/auth/callback"
	cfg.Discord.Scopes = []string{"identify", "email"}

	got, err := OAuthConfig(*cfg)
	if err != nil {
		t.Fatalf("OAuthConfig() error = %v", err)
	}

	if got.ClientID != cfg.Discord.ClientID {
		t.Errorf("ClientID = %q, want %q", got.ClientID, cfg.Discord.ClientID)
	}
	if got.ClientSecret != cfg.Discord.ClientSecret {
		t.Errorf("ClientSecret = %q, want configured secret", got.ClientSecret)
	}
	if got.RedirectURL != cfg.Discord.RedirectURI {
		t.Errorf("RedirectURL = %q, want %q", got.RedirectURL, cfg.Discord.RedirectURI)
	}
	if !reflect.DeepEqual(got.Scopes, cfg.Discord.Scopes) {
		t.Errorf("Scopes = %v, want %v", got.Scopes, cfg.Discord.Scopes)
	}
	if got.Endpoint.AuthURL == "" || got.Endpoint.TokenURL == "" {
		t.Errorf("Discord OAuth endpoint URLs must be configured, got %+v", got.Endpoint)
	}
	if got.Endpoint.AuthStyle == 0 {
		t.Error("Discord OAuth token auth style is unset")
	}
}

func TestOAuthConfigRequiresCredentialsAndRedirectURI(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*config.Config)
	}{
		{name: "client ID", mutate: func(c *config.Config) { c.Discord.ClientID = "" }},
		{name: "client secret", mutate: func(c *config.Config) { c.Discord.ClientSecret = "" }},
		{name: "redirect URI", mutate: func(c *config.Config) { c.Discord.RedirectURI = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Discord.ClientID = "client-id"
			cfg.Discord.ClientSecret = "client-secret"
			cfg.Discord.RedirectURI = "https://example.test/callback"
			tc.mutate(cfg)

			if _, err := OAuthConfig(*cfg); err == nil {
				t.Fatal("OAuthConfig() error = nil, want configuration error")
			}
		})
	}
}

func TestNewDiscordHTTPClient(t *testing.T) {
	client := NewDiscordHTTPClient()
	if client == nil {
		t.Fatal("NewDiscordHTTPClient() = nil")
	}
	if client.Timeout != 10*time.Second {
		t.Errorf("HTTP client timeout = %s, want %s", client.Timeout, 10*time.Second)
	}
	if _, ok := client.Transport.(http.RoundTripper); !ok && client.Transport != nil {
		t.Errorf("HTTP client transport %T does not implement http.RoundTripper", client.Transport)
	}
}
