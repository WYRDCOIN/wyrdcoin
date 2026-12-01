package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"golang.org/x/oauth2"

	"github.com/wrydcoin/backend/internal/config"
	"github.com/wrydcoin/backend/internal/models"
)

const discordUserEndpoint = discordAPIBaseURL + "/users/@me"

// OAuthService handles Discord authorization, token exchange, and profile lookup.
// Discord OAuth tokens are used transiently during login and are not persisted.
type OAuthService struct {
	config     *oauth2.Config
	httpClient *http.Client
	userURL    string
}

// NewOAuthService constructs a Discord OAuth service from application configuration.
func NewOAuthService(cfg config.Config) (*OAuthService, error) {
	oauthConfig, err := OAuthConfig(cfg)
	if err != nil {
		return nil, err
	}
	return NewOAuthServiceWithClient(oauthConfig, NewDiscordHTTPClient())
}

// NewOAuthServiceWithClient allows supplying an HTTP client and OAuth endpoints,
// which is useful for controlled deployments and tests.
func NewOAuthServiceWithClient(oauthConfig *oauth2.Config, client *http.Client) (*OAuthService, error) {
	if oauthConfig == nil {
		return nil, fmt.Errorf("OAuth config is required")
	}
	if oauthConfig.ClientID == "" || oauthConfig.ClientSecret == "" || oauthConfig.RedirectURL == "" {
		return nil, fmt.Errorf("OAuth client ID, secret, and redirect URL are required")
	}
	if oauthConfig.Endpoint.AuthURL == "" || oauthConfig.Endpoint.TokenURL == "" {
		return nil, fmt.Errorf("OAuth authorization and token endpoints are required")
	}
	if client == nil {
		client = NewDiscordHTTPClient()
	}
	return &OAuthService{config: oauthConfig, httpClient: client, userURL: discordUserEndpoint}, nil
}

// AuthorizationURL returns the Discord authorization URL containing the state
// value used to protect the callback against CSRF.
func (s *OAuthService) AuthorizationURL(state string) (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	if strings.TrimSpace(state) == "" {
		return "", fmt.Errorf("OAuth state is required")
	}
	return s.config.AuthCodeURL(state), nil
}

// Exchange exchanges a Discord authorization code for an OAuth token.
func (s *OAuthService) Exchange(ctx context.Context, code string) (*oauth2.Token, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("OAuth authorization code is required")
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.httpClient)
	token, err := s.config.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange Discord OAuth code: %w", err)
	}
	return token, nil
}

// FetchUser retrieves the authenticated Discord profile using an OAuth token.
func (s *OAuthService) FetchUser(ctx context.Context, token *oauth2.Token) (models.DiscordUser, error) {
	if err := s.validate(); err != nil {
		return models.DiscordUser{}, err
	}
	if token == nil || !token.Valid() {
		return models.DiscordUser{}, fmt.Errorf("valid Discord OAuth token is required")
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.httpClient)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.userURL, nil)
	if err != nil {
		return models.DiscordUser{}, fmt.Errorf("create Discord profile request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token.AccessToken)
	request.Header.Set("Accept", "application/json")

	response, err := s.httpClient.Do(request)
	if err != nil {
		return models.DiscordUser{}, fmt.Errorf("fetch Discord profile: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return models.DiscordUser{}, fmt.Errorf("fetch Discord profile: unexpected HTTP status %s", response.Status)
	}
	var profile struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Verified bool   `json:"verified"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	if err := decoder.Decode(&profile); err != nil {
		return models.DiscordUser{}, fmt.Errorf("decode Discord profile: %w", err)
	}
	if strings.TrimSpace(profile.ID) == "" {
		return models.DiscordUser{}, fmt.Errorf("Discord profile is missing its user ID")
	}
	return models.DiscordUser{DiscordID: profile.ID, Username: profile.Username, Verified: profile.Verified}, nil
}

// CompleteLogin exchanges the code and fetches the associated Discord profile.
func (s *OAuthService) CompleteLogin(ctx context.Context, code string) (models.DiscordUser, *oauth2.Token, error) {
	token, err := s.Exchange(ctx, code)
	if err != nil {
		return models.DiscordUser{}, nil, err
	}
	user, err := s.FetchUser(ctx, token)
	if err != nil {
		return models.DiscordUser{}, nil, err
	}
	return user, token, nil
}

// SetUserURLForTesting replaces the profile endpoint for controlled integration tests.
func (s *OAuthService) SetUserURLForTesting(userURL string) {
	if s != nil && strings.TrimSpace(userURL) != "" {
		s.userURL = userURL
	}
}

func (s *OAuthService) validate() error {
	if s == nil || s.config == nil || s.httpClient == nil {
		return fmt.Errorf("OAuth service is not initialized")
	}
	return nil
}
