//go:build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

const (
	oauthClientID = "e2e-client"
	oauthSecret   = "e2e-secret"
	oauthCode     = "e2e-code"
	oauthToken    = "e2e-access-token"
	discordID     = "123456789"
)

func fakeDiscord(t *testing.T) *httptest.Server {
	t.Helper()
	var exchanged atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth2/authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		redirect := query.Get("redirect_uri")
		state := query.Get("state")
		parsed, err := url.Parse(redirect)
		if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.Path != "/auth/callback" || state == "" || query.Get("client_id") != oauthClientID || query.Get("response_type") != "code" || query.Get("scope") != "identify" {
			http.Error(w, "invalid authorization request", http.StatusBadRequest)
			return
		}
		parsed.RawQuery = url.Values{"code": {oauthCode}, "state": {state}}.Encode()
		http.Redirect(w, r, parsed.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		if !ok || id != oauthClientID || secret != oauthSecret || r.ParseForm() != nil || r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != oauthCode || exchanged.Swap(true) {
			http.Error(w, "invalid token exchange", http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"access_token": oauthToken, "token_type": "Bearer", "expires_in": 600})
	})
	mux.HandleFunc("GET /users/@me", func(w http.ResponseWriter, r *http.Request) {
		if !exchanged.Load() || r.Header.Get("Authorization") != "Bearer "+oauthToken {
			http.Error(w, "missing OAuth access token", http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]any{"id": discordID, "username": "wallet-tester", "verified": true})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
