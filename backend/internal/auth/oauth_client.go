// Package auth contains authentication (Discord OAuth).
package auth

import (
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/wyrdcoin/backend/internal/config"
)

const (
	discordAPIBaseURL = "https://discord.com/api"
	discordTokenURL   = discordAPIBaseURL + "/oauth2/token"
)

// OAuthConfig builds the OAuth2 configuration used to authorize users with
// Discord. Client credentials are supplied by application configuration.
func OAuthConfig(cfg config.Config) (*oauth2.Config, error) {
	if cfg.Discord.ClientID == "" {
		return nil, fmt.Errorf("Discord client ID cannot be empty")
	}
	if cfg.Discord.ClientSecret == "" {
		return nil, fmt.Errorf("Discord client secret cannot be empty")
	}
	if cfg.Discord.RedirectURI == "" {
		return nil, fmt.Errorf("Discord redirect URI cannot be empty")
	}

	return &oauth2.Config{
		ClientID:     cfg.Discord.ClientID,
		ClientSecret: cfg.Discord.ClientSecret,
		RedirectURL:  cfg.Discord.RedirectURI,
		Scopes:       append([]string(nil), cfg.Discord.Scopes...),
		Endpoint: oauth2.Endpoint{
			AuthURL:   discordAPIBaseURL + "/oauth2/authorize",
			TokenURL:  discordTokenURL,
			AuthStyle: oauth2.AuthStyleInHeader,
		},
	}, nil
}

// NewDiscordHTTPClient creates the HTTP client used for Discord API requests.
// Its timeout prevents API calls from holding a request handler indefinitely.
func NewDiscordHTTPClient() *http.Client {
	return &http.Client{Timeout: defaultDiscordHTTPTimeout}
}

const defaultDiscordHTTPTimeout = 10 * time.Second
