package middleware

import (
	"context"
	"net/http"
	"strings"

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

// RequireAuth validates a bearer session token and attaches its user to the
// request context. Requests without a valid session receive HTTP 401.
func RequireAuth(store auth.SessionStore, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			errors.WriteHTTP(w, errors.Wrap("authentication is unavailable", http.StatusInternalServerError, nil))
			return
		}

		token := bearerToken(r)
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

// Logout invalidates the bearer session associated with the request. It is
// intended to wrap a logout handler and passes through if no valid token exists.
func Logout(store auth.SessionStore, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if store != nil {
			if token := bearerToken(r); token != "" {
				store.Delete(token)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func bearerToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(value) < len("Bearer ") || !strings.EqualFold(value[:len("Bearer ")], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(value[len("Bearer "):])
}
