package api

import (
	"context"
	"net/http"
	"net/http/httptest"

	"testing"
	"time"

	"github.com/wrydcoin/backend/handlers"
	"github.com/wrydcoin/backend/internal/auth"
	"github.com/wrydcoin/backend/internal/models"
)

type routeAuthService struct{}

type routeUserResolver struct{}

func (routeUserResolver) CreateUserFromDiscord(_ context.Context, discordUser models.DiscordUser) (models.User, error) {
	return models.User{ID: 1, DiscordID: discordUser.DiscordID}, nil
}

func (routeAuthService) AuthorizationURL(state string) (string, error) {
	return "https://discord.example/authorize?state=" + state, nil
}

func (routeAuthService) Login(_ context.Context, store auth.SessionStore, _ string, ttl time.Duration, _ ...auth.DiscordUserResolver) (models.DiscordUser, error) {
	return store.Create(models.DiscordUser{DiscordID: "discord-route-user"}, ttl)
}

func TestAuthRoutesDispatchToHandlerAndEnforceMethods(t *testing.T) {
	store := auth.NewMemorySessionStore()
	authHandler := handlers.NewAuthHandler(routeAuthService{}, store, routeUserResolver{})
	mux := SetupRoutesWithAuth(authHandler)

	for _, tc := range []struct {
		path       string
		method     string
		wantStatus int
	}{

		{path: "/auth/login", method: http.MethodGet, wantStatus: http.StatusTemporaryRedirect},
		{path: "/auth/login", method: http.MethodPost, wantStatus: http.StatusMethodNotAllowed},
		{path: "/auth/callback", method: http.MethodGet, wantStatus: http.StatusBadRequest},
		{path: "/auth/callback", method: http.MethodPost, wantStatus: http.StatusMethodNotAllowed},
		{path: "/auth/register", method: http.MethodGet, wantStatus: http.StatusBadRequest},
		{path: "/auth/register", method: http.MethodPost, wantStatus: http.StatusMethodNotAllowed},
		{path: "/auth/logout", method: http.MethodPost, wantStatus: http.StatusUnauthorized},
		{path: "/auth/refresh", method: http.MethodPost, wantStatus: http.StatusUnauthorized},
	} {
		t.Run(tc.path+"/"+tc.method, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
			if recorder.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d; body=%s", recorder.Code, tc.wantStatus, recorder.Body.String())
			}
		})
	}
}

func TestAuthRoutesUnavailableWithoutHandler(t *testing.T) {
	mux := SetupRoutesWithAuth(nil)
	for _, tc := range []struct {
		path   string
		method string
	}{
		{path: "/auth/login", method: http.MethodGet},
		{path: "/auth/callback", method: http.MethodGet},
		{path: "/auth/register", method: http.MethodGet},
		{path: "/auth/logout", method: http.MethodPost},
		{path: "/auth/refresh", method: http.MethodPost},
	} {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
		if recorder.Code != http.StatusServiceUnavailable {
			t.Errorf("%s status = %d, want %d", tc.path, recorder.Code, http.StatusServiceUnavailable)
		}
	}
}

func TestProtectedPrefixIsUnavailableUntilConfigured(t *testing.T) {
	mux := SetupRoutesWithAuth(nil)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/protected/resource", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("protected prefix status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
