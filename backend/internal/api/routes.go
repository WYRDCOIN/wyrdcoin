package api

import (
	"net/http"

	"github.com/wrydcoin/backend/handlers"
	"github.com/wrydcoin/backend/internal/db"
	"github.com/wrydcoin/backend/internal/logging"
)

// SetupRoutes sets up the HTTP routes.
func SetupRoutes(_ *db.Connection, _ *logging.Logger) *http.ServeMux {
	return SetupRoutesWithAuth(nil)
}

// SetupRoutesWithAuth registers the auth endpoints and protected API prefix using
// the supplied handler. Passing nil leaves auth endpoints unavailable rather than
// exposing unconfigured flows.
func SetupRoutesWithAuth(authHandler *handlers.AuthHandler) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})

	register := func(pattern string, handler http.HandlerFunc, method string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != method {
				w.Header().Set("Allow", method)
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if handler == nil {
				http.Error(w, "not configured", http.StatusServiceUnavailable)
				return
			}
			handler(w, r)
		})
	}

	var login, callback, logout, refresh, sessionUser http.HandlerFunc
	if authHandler != nil {
		login = authHandler.Login
		callback = authHandler.Register
		logout = authHandler.Logout
		refresh = authHandler.Refresh
		sessionUser = authHandler.SessionUser
	}
	register("/auth/login", login, http.MethodGet)
	register("/auth/callback", callback, http.MethodGet)
	register("/auth/register", callback, http.MethodGet)
	register("/auth/logout", logout, http.MethodPost)
	register("/auth/refresh", refresh, http.MethodPost)
	register("/auth/me", sessionUser, http.MethodGet)
	mux.HandleFunc("/protected/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not configured", http.StatusServiceUnavailable)
	})

	for _, path := range []string{"/wallet/balance", "/wallet/info", "/wallet/history", "/wallet/transfer"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "not implemented", http.StatusNotImplemented)
		})
	}
	return mux
}
