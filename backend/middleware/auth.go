package middleware

import (
	"context"
	"net/http"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/models"
)

type contextKey struct{}

var discordUserContextKey contextKey

// AuthenticatedUser returns the Discord user attached to a request by RequireAuth.
func AuthenticatedUser(ctx context.Context) (models.DiscordUser, bool) {
	if ctx == nil {
		return models.DiscordUser{}, false
	}
	user, ok := ctx.Value(discordUserContextKey).(models.DiscordUser)
	return user, ok
}

// RequireAuth validates the default session cookie and attaches the
// authenticated user to the request context.
func RequireAuth(store auth.SessionStore, next http.Handler) http.Handler {
	return RequireAuthWithCookie(store, auth.DefaultSessionCookieName, next)
}

// RequireAuthWithCookie uses the given cookie name, or the default if empty.
func RequireAuthWithCookie(store auth.SessionStore, cookieName string, next http.Handler) http.Handler {
	if cookieName == "" {
		cookieName = auth.DefaultSessionCookieName
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			errors.WriteHTTP(w, errors.Wrap("authentication is unavailable", http.StatusInternalServerError, nil))
			return
		}

		token, err := auth.RequestSessionToken(r, cookieName)
		if err != nil {
			errors.WriteHTTP(w, err)
			return
		}
		if token == "" {
			errors.WriteHTTP(w, errors.Wrap("authentication required", http.StatusUnauthorized, nil))
			return
		}

		user, ok := store.Get(token)
		if !ok {
			errors.WriteHTTP(w, errors.Wrap("invalid or expired session", http.StatusUnauthorized, nil))
			return
		}
		user.SessionToken = ""
		user.TokenExpiry = user.TokenExpiry.UTC()
		ctx := context.WithValue(r.Context(), discordUserContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
