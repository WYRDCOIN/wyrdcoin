package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/wrydcoin/backend/internal/models"
)

// DiscordUserResolver associates an authenticated Discord profile with its
// persistent application user record.
type DiscordUserResolver interface {
	CreateUserFromDiscord(ctx context.Context, discordUser models.DiscordUser) (models.User, error)
}

// OAuthLoginService starts Discord OAuth and exchanges a callback code for a
// profile and application session. A resolver may be supplied to persistently
// associate that profile with its application user.
type OAuthLoginService interface {
	AuthorizationURL(state string) (string, error)
	Login(ctx context.Context, store SessionStore, code string, ttl time.Duration, resolvers ...DiscordUserResolver) (models.DiscordUser, error)
}

// Login exchanges a callback code, fetches the Discord profile, optionally
// resolves it to a persistent application user, and creates a WYRDCOIN session.
// Discord OAuth tokens are not retained.
func (s *OAuthService) Login(ctx context.Context, store SessionStore, code string, ttl time.Duration, resolvers ...DiscordUserResolver) (models.DiscordUser, error) {
	if store == nil {
		return models.DiscordUser{}, fmt.Errorf("session store is required")
	}
	user, _, err := s.CompleteLogin(ctx, code)
	if err != nil {
		return models.DiscordUser{}, err
	}
	if len(resolvers) > 1 {
		return models.DiscordUser{}, fmt.Errorf("at most one Discord user resolver may be provided")
	}
	if len(resolvers) == 1 {
		if resolvers[0] == nil {
			return models.DiscordUser{}, fmt.Errorf("Discord user resolver is required")
		}
		if _, err := resolvers[0].CreateUserFromDiscord(ctx, user); err != nil {
			return models.DiscordUser{}, fmt.Errorf("resolve persistent user from Discord profile: %w", err)
		}
	}
	return store.Create(user, ttl)
}
