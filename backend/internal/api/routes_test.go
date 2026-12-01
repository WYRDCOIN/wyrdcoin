package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wrydcoin/backend/handlers"
	"github.com/wrydcoin/backend/internal/auth"
	"github.com/wrydcoin/backend/internal/blockchain"
	"github.com/wrydcoin/backend/internal/models"
	"github.com/wrydcoin/backend/internal/services"
)

type routeAuthService struct{}
type routeUserResolver struct{}
type routeWalletUsers struct{}
type routeWalletOperations struct{}

func (routeWalletUsers) GetUserByID(context.Context, int64) (models.User, error) {
	return models.User{}, nil
}
func (routeWalletUsers) GetUserByDiscordID(_ context.Context, discordID string) (models.User, error) {
	return models.User{ID: 7, DiscordID: discordID}, nil
}
func (routeWalletUsers) CreateUser(context.Context, *models.User) error { return nil }
func (routeWalletUsers) UpdateUser(context.Context, *models.User) error { return nil }

func (routeWalletOperations) GetBalance(_ context.Context, userID int64) (string, error) {
	if userID != 7 {
		return "", errors.New("unexpected user ID")
	}
	return "1", nil
}
func (routeWalletOperations) GetWalletInfo(context.Context, int64) (*services.WalletInfo, error) {
	return &services.WalletInfo{Account: "nano_route", AccountInfo: &blockchain.AccountInfo{Frontier: "frontier", Balance: "5"}}, nil
}
func (routeWalletOperations) GetTransactionHistory(context.Context, int64, int, string) (*blockchain.AccountHistory, error) {
	return &blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{}}, nil
}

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

func TestWalletRoutesRequireAuthAndDispatch(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-wallet"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	walletHandler := handlers.NewWalletHandler(routeWalletOperations{})
	mux := SetupRoutesWithWallet(nil, walletHandler, sessions, routeWalletUsers{})
	for _, path := range []string{"/wallet", "/wallet/nano_route/history"} {
		t.Run(path, func(t *testing.T) {
			unauthorized := httptest.NewRecorder()
			mux.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, path, nil))
			if unauthorized.Code != http.StatusUnauthorized {
				t.Errorf("unauthenticated status = %d, want 401", unauthorized.Code)
			}

			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.Header.Set("Authorization", "Bearer "+user.SessionToken)
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK {
				t.Errorf("authenticated status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
			}

			wrongMethod := httptest.NewRecorder()
			mux.ServeHTTP(wrongMethod, httptest.NewRequest(http.MethodPost, path, nil))
			if wrongMethod.Code != http.StatusMethodNotAllowed {
				t.Errorf("POST status = %d, want 405", wrongMethod.Code)
			}
		})
	}
}

func TestWalletHistoryRouteRejectsUnownedAccount(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-wallet"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	mux := SetupRoutesWithWallet(nil, handlers.NewWalletHandler(routeWalletOperations{}), sessions, routeWalletUsers{})
	request := httptest.NewRequest(http.MethodGet, "/wallet/nano_other/history", nil)
	request.Header.Set("Authorization", "Bearer "+user.SessionToken)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Errorf("unowned account status = %d, want 404; body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestWalletRoutesUnavailableWithoutDependencies(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, nil, nil)
	for _, path := range []string{"/wallet", "/wallet/nano_route/history"} {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusServiceUnavailable {
			t.Errorf("%s status = %d, want 503", path, recorder.Code)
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
