package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/models"
)

type fakeAuthService struct {
	loginUser models.DiscordUser
	loginErr  error
}

func (s fakeAuthService) AuthorizationURL(state string) (string, error) {
	return "https://discord.example/authorize?state=" + url.QueryEscape(state), nil
}

func (s fakeAuthService) Login(_ context.Context, store auth.SessionStore, code string, ttl time.Duration, _ ...auth.DiscordUserResolver) (models.DiscordUser, error) {
	if s.loginErr != nil {
		return models.DiscordUser{}, s.loginErr
	}
	if code != "oauth-code" {
		return models.DiscordUser{}, errors.New("unexpected code")
	}
	return store.Create(s.loginUser, ttl)
}

type fakeUserResolver struct{}

func (fakeUserResolver) CreateUserFromDiscord(_ context.Context, discordUser models.DiscordUser) (models.User, error) {
	return models.User{ID: 1, DiscordID: discordUser.DiscordID}, nil
}

func newTestAuthHandler(user models.DiscordUser) (*AuthHandler, *auth.MemorySessionStore) {
	store := auth.NewMemorySessionStore()
	return NewAuthHandler(fakeAuthService{loginUser: user}, store, fakeUserResolver{}), store
}

func TestAuthHandlerLoginCreatesStateAndRedirects(t *testing.T) {
	handler, _ := newTestAuthHandler(models.DiscordUser{DiscordID: "discord-42"})
	recorder := httptest.NewRecorder()
	handler.Login(recorder, httptest.NewRequest(http.MethodGet, "/auth/login", nil))
	if recorder.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusTemporaryRedirect)
	}
	location, err := url.Parse(recorder.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect URL: %v", err)
	}
	state := location.Query().Get("state")
	if len(state) < 40 {
		t.Fatalf("OAuth state length = %d, want at least 40", len(state))
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != oauthStateCookie || cookies[0].Value != state || !cookies[0].HttpOnly {
		t.Fatalf("state cookie = %+v, want HttpOnly cookie matching state", cookies)
	}
}

func TestAuthHandlerRegisterCompletesOAuthWithoutExposingSessionSecrets(t *testing.T) {
	handler, store := newTestAuthHandler(models.DiscordUser{DiscordID: "discord-42", Username: "tester", Verified: true})
	state := "valid-csrf-state"
	request := httptest.NewRequest(http.MethodGet, "/auth/register?code=oauth-code&state="+url.QueryEscape(state), nil)
	request.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: state})
	request.Header.Set("Accept", "application/json, text/html;q=0.5")
	recorder := httptest.NewRecorder()
	handler.Register(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	var response struct {
		User      publicDiscordUser `json:"user"`
		ExpiresAt time.Time         `json:"expires_at"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.User.DiscordID != "discord-42" || response.User.Username != "tester" || !response.User.Verified {
		t.Errorf("user = %+v, want Discord profile", response.User)
	}
	if strings.Contains(recorder.Body.String(), "session_token") || strings.Contains(recorder.Body.String(), "oauth-code") {
		t.Error("response leaked a session token or OAuth code")
	}
	if response.ExpiresAt.IsZero() {
		t.Error("expires_at is zero")
	}
	var sessionCookie *http.Cookie
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "wyrdcoin_session" {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.Value == "" {
		t.Fatalf("session cookie = %+v, want non-empty HttpOnly cookie", sessionCookie)
	}
	if _, ok := store.Get(sessionCookie.Value); !ok {
		t.Error("session cookie does not identify a stored session")
	}
}

func TestAuthHandlerRegisterRejectsInvalidCallbacks(t *testing.T) {
	handler, store := newTestAuthHandler(models.DiscordUser{DiscordID: "discord-42"})
	for _, tc := range []struct {
		name  string
		query string
		state string
	}{
		{name: "missing state cookie", query: "code=oauth-code&state=state"},
		{name: "mismatched state", query: "code=oauth-code&state=other", state: "state"},
		{name: "provider denied", query: "error=access_denied&state=state", state: "state"},
		{name: "missing code", query: "state=state", state: "state"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/auth/register?"+tc.query, nil)
			if tc.state != "" {
				request.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: tc.state})
			}
			recorder := httptest.NewRecorder()
			handler.Register(recorder, request)
			if recorder.Code < 400 || recorder.Code > 499 {
				t.Errorf("status = %d, want 4xx", recorder.Code)
			}
			if recorder.Header().Get("Set-Cookie") == "" && tc.state != "" {
				t.Error("callback did not clear one-use state cookie")
			}
		})
	}
	if deleted, err := store.DeleteExpired(); err != nil || deleted != 0 {
		t.Errorf("unexpected session state, DeleteExpired() = (%d, %v)", deleted, err)
	}
}

func TestAuthHandlerLogoutAndRefresh(t *testing.T) {
	handler, store := newTestAuthHandler(models.DiscordUser{DiscordID: "discord-1", Username: "tester"})
	original, err := store.Create(models.DiscordUser{DiscordID: "discord-1", Username: "tester"}, time.Hour)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	refreshRequest := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	refreshRequest.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: original.SessionToken})
	refreshRecorder := httptest.NewRecorder()
	handler.Refresh(refreshRecorder, refreshRequest)
	if refreshRecorder.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, want %d; body=%s", refreshRecorder.Code, http.StatusOK, refreshRecorder.Body.String())
	}
	if _, ok := store.Get(original.SessionToken); ok {
		t.Error("refresh left the old session valid")
	}
	refreshedCookies := refreshRecorder.Result().Cookies()
	if len(refreshedCookies) == 0 {
		t.Fatal("refresh did not set a session cookie")
	}
	refreshedCookie := refreshedCookies[len(refreshedCookies)-1]
	if refreshedCookie.Name != "wyrdcoin_session" || refreshedCookie.Value == original.SessionToken || !refreshedCookie.HttpOnly {
		t.Fatalf("refreshed cookie = %+v, want fresh HttpOnly session cookie", refreshedCookie)
	}
	if _, ok := store.Get(refreshedCookie.Value); !ok {
		t.Error("refreshed cookie does not identify a valid session")
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	logoutRequest.AddCookie(refreshedCookie)
	logoutRecorder := httptest.NewRecorder()
	handler.Logout(logoutRecorder, logoutRequest)
	if logoutRecorder.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want %d", logoutRecorder.Code, http.StatusNoContent)
	}
	if _, ok := store.Get(refreshedCookie.Value); ok {
		t.Error("logout did not invalidate session")
	}
}

func TestAuthHandlerSessionUser(t *testing.T) {
	profile := models.DiscordUser{DiscordID: "discord-42", Username: "tester", Verified: true}
	handler, store := newTestAuthHandler(profile)
	session, err := store.Create(profile, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, method, token string
		status              int
	}{
		{name: "valid cookie", method: http.MethodGet, token: session.SessionToken, status: http.StatusOK},
		{name: "missing cookie", method: http.MethodGet, status: http.StatusUnauthorized},
		{name: "unknown token", method: http.MethodGet, token: "unknown", status: http.StatusUnauthorized},
		{name: "wrong method", method: http.MethodPost, token: session.SessionToken, status: http.StatusMethodNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, "/auth/me", nil)
			if tc.token != "" {
				request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: tc.token})
			}
			recorder := httptest.NewRecorder()
			handler.SessionUser(recorder, request)
			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.status, recorder.Body.String())
			}
			if tc.status == http.StatusMethodNotAllowed && recorder.Header().Get("Allow") != http.MethodGet {
				t.Errorf("Allow = %q, want GET", recorder.Header().Get("Allow"))
			}
			if recorder.Header().Get("Set-Cookie") != "" || strings.Contains(recorder.Body.String(), session.SessionToken) {
				t.Fatal("session lookup unexpectedly returned a session cookie or token")
			}
			if tc.status == http.StatusOK {
				var got authResponse
				if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				want := publicDiscordUser{DiscordID: profile.DiscordID, Username: profile.Username, Verified: profile.Verified}
				if got.User != want || !got.ExpiresAt.Equal(session.TokenExpiry) {
					t.Errorf("session response = %+v, want profile %+v and expiry %v", got, want, session.TokenExpiry)
				}
			}
		})
	}
}

func TestAuthHandlerSessionEndpointsRequireValidSessionAndPOST(t *testing.T) {
	handler, _ := newTestAuthHandler(models.DiscordUser{DiscordID: "discord-42"})
	for _, endpoint := range []struct {
		name string
		h    http.HandlerFunc
	}{
		{name: "logout", h: handler.Logout},
		{name: "refresh", h: handler.Refresh},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			wrongMethod := httptest.NewRecorder()
			endpoint.h(wrongMethod, httptest.NewRequest(http.MethodGet, "/auth/"+endpoint.name, nil))
			if wrongMethod.Code != http.StatusMethodNotAllowed {
				t.Errorf("GET status = %d, want %d", wrongMethod.Code, http.StatusMethodNotAllowed)
			}
			recorder := httptest.NewRecorder()
			endpoint.h(recorder, httptest.NewRequest(http.MethodPost, "/auth/"+endpoint.name, nil))
			if recorder.Code != http.StatusUnauthorized {
				t.Errorf("unauthenticated status = %d, want %d", recorder.Code, http.StatusUnauthorized)
			}
		})
	}
}
