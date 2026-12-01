package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wrydcoin/backend/internal/auth"
	"github.com/wrydcoin/backend/internal/models"
)

func TestRequireAuthAttachesUserWithoutSessionSecrets(t *testing.T) {
	store := auth.NewMemorySessionStore()
	created, err := store.Create(models.DiscordUser{DiscordID: "discord-123", Username: "tester", Verified: true}, time.Minute)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := AuthenticatedUser(r.Context())
		if !ok {
			t.Fatal("AuthenticatedUser() not found in request context")
		}
		if user.DiscordID != created.DiscordID || user.Username != created.Username || !user.Verified {
			t.Errorf("AuthenticatedUser() = %+v, want stored profile", user)
		}
		if user.SessionToken != "" {
			t.Error("session token leaked into request context")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	handler := RequireAuth(store, next)
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	request.Header.Set("Authorization", "bEaReR "+created.SessionToken)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusNoContent, recorder.Body.String())
	}
}

func TestRequireAuthRejectsMissingAndInvalidSessions(t *testing.T) {
	store := auth.NewMemorySessionStore()
	nextCalled := false
	handler := RequireAuth(store, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		nextCalled = true
	}))
	for _, tc := range []struct {
		name   string
		header string
	}{
		{name: "missing", header: ""},
		{name: "wrong scheme", header: "Basic token"},
		{name: "empty bearer token", header: "Bearer   "},
		{name: "unknown token", header: "Bearer invalid-token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nextCalled = false
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tc.header != "" {
				request.Header.Set("Authorization", tc.header)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
			}
			if nextCalled {
				t.Error("protected handler was called for unauthenticated request")
			}
		})
	}
}

func TestRequireAuthRejectsExpiredSession(t *testing.T) {
	store := auth.NewMemorySessionStore()
	created, err := store.Create(models.DiscordUser{DiscordID: "discord-123"}, time.Second)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	store.Delete(created.SessionToken)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	request.Header.Set("Authorization", "Bearer "+created.SessionToken)
	RequireAuth(store, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("protected handler called for deleted session")
	})).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestRequireAuthRejectsMissingStore(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	request.Header.Set("Authorization", "Bearer token")
	RequireAuth(nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("protected handler called without session store")
	})).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestLogoutInvalidatesBearerSession(t *testing.T) {
	store := auth.NewMemorySessionStore()
	created, err := store.Create(models.DiscordUser{DiscordID: "discord-123"}, time.Minute)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	nextCalled := false
	handler := Logout(store, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	request.Header.Set("Authorization", "Bearer "+created.SessionToken)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent || !nextCalled {
		t.Errorf("response = (%d, next called %v), want (204, true)", recorder.Code, nextCalled)
	}
	if _, ok := store.Get(created.SessionToken); ok {
		t.Error("session remains valid after logout")
	}
}

func TestLogoutWithoutTokenPassesThrough(t *testing.T) {
	called := false
	handler := Logout(nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/auth/logout", nil))
	if !called || recorder.Code != http.StatusNoContent {
		t.Errorf("logout handler called = %v, status = %d; want true, 204", called, recorder.Code)
	}
}

func TestAuthenticatedUserMissingContext(t *testing.T) {
	if _, ok := AuthenticatedUser(context.TODO()); ok {
		t.Error("AuthenticatedUser(nil) found a user")
	}
	if _, ok := AuthenticatedUser(httptest.NewRequest(http.MethodGet, "/", nil).Context()); ok {
		t.Error("AuthenticatedUser(empty context) found a user")
	}
}

func TestUnauthorizedErrorIsJSON(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	RequireAuth(auth.NewMemorySessionStore(), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(recorder, request)
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if !strings.Contains(recorder.Body.String(), "authentication required") {
		t.Errorf("response body = %q, want authentication error", recorder.Body.String())
	}
}
