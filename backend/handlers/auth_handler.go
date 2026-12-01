package handlers

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/models"
)

const (
	defaultSessionTTL = 24 * time.Hour
	oauthStateCookie  = "wyrdcoin_oauth_state"
)

// AuthHandler handles Discord OAuth login and WYRDCOIN session lifecycle.
type AuthHandler struct {
	BaseHandler
	OAuth             auth.OAuthLoginService
	Sessions          auth.SessionStore
	Users             auth.DiscordUserResolver
	SessionTTL        time.Duration
	StateTTL          time.Duration
	SecureCookie      bool
	StateCookieName   string
	SessionCookieName string
}

// NewAuthHandler creates an auth handler with the default application session lifetime.
func NewAuthHandler(oauthService auth.OAuthLoginService, sessions auth.SessionStore, users ...auth.DiscordUserResolver) *AuthHandler {
	handler := &AuthHandler{OAuth: oauthService, Sessions: sessions, SessionTTL: defaultSessionTTL, StateTTL: 10 * time.Minute, StateCookieName: oauthStateCookie, SessionCookieName: auth.DefaultSessionCookieName}
	if len(users) == 1 {
		handler.Users = users[0]
	}
	return handler
}

// Login starts the Discord OAuth flow. The state is random, short-lived, bound
// to this browser by an HttpOnly cookie, and consumed by the callback.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if !h.valid(w) {
		return
	}
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		h.WriteError(w, err)
		return
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	authorizationURL, err := h.OAuth.AuthorizationURL(state)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	ttl := h.StateTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	http.SetCookie(w, &http.Cookie{Name: h.stateCookieName(), Value: state, Path: "/auth/callback", MaxAge: int(ttl.Seconds()), Expires: time.Now().Add(ttl), HttpOnly: true, Secure: h.SecureCookie, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, authorizationURL, http.StatusTemporaryRedirect)
}

// Register completes the Discord OAuth callback, verifies its state cookie,
// and creates an application session. Registration and login share this flow.
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if !h.valid(w) {
		return
	}
	cookie, err := r.Cookie(h.stateCookieName())
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		h.WriteError(w, apperrors.New("OAuth state is missing or expired", http.StatusBadRequest))
		return
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		http.SetCookie(w, expiredCookie(h.stateCookieName(), "/auth/callback", h.SecureCookie))
		h.WriteError(w, apperrors.New("OAuth state is invalid", http.StatusBadRequest))
		return
	}
	http.SetCookie(w, expiredCookie(h.stateCookieName(), "/auth/callback", h.SecureCookie))
	if providerErr := r.URL.Query().Get("error"); providerErr != "" {
		h.WriteError(w, apperrors.New("Discord authorization was denied", http.StatusUnauthorized))
		return
	}
	code := r.URL.Query().Get("code")
	if strings.TrimSpace(code) == "" {
		h.WriteError(w, apperrors.New("OAuth authorization code is required", http.StatusBadRequest))
		return
	}
	user, err := h.OAuth.Login(r.Context(), h.Sessions, code, h.sessionTTL(), h.Users)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	h.setSessionCookie(w, user)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Accept")
	if acceptsHTML(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	h.WriteJSON(w, http.StatusOK, authResponse{User: publicUser(user), ExpiresAt: user.TokenExpiry})
}

// Treat an explicit HTML preference as a browser callback. Missing Accept and
// wildcard Accept headers retain the JSON response for API clients.
func acceptsHTML(r *http.Request) bool {
	var htmlQuality, jsonQuality float64
	for _, header := range r.Header.Values("Accept") {
		for _, item := range strings.Split(header, ",") {
			mediaType, params, err := mime.ParseMediaType(item)
			if err != nil {
				continue
			}
			quality := 1.0
			if q, ok := params["q"]; ok {
				quality, err = strconv.ParseFloat(q, 64)
				if err != nil || !(quality > 0 && quality <= 1) {
					continue
				}
			}
			switch mediaType {
			case "text/html":
				htmlQuality = max(htmlQuality, quality)
			case "application/json":
				jsonQuality = max(jsonQuality, quality)
			}
		}
	}
	return htmlQuality > jsonQuality
}

// Logout invalidates the presented application session and clears its cookie.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil || h.Sessions == nil {
		h.WriteError(w, fmt.Errorf("auth session store is not initialized"))
		return
	}
	token, err := auth.RequestSessionToken(r, h.sessionCookieName())
	if err != nil {
		h.WriteError(w, err)
		return
	}
	if token == "" || !auth.Logout(h.Sessions, token) {
		h.WriteError(w, apperrors.New("authenticated session is required", http.StatusUnauthorized))
		return
	}
	http.SetCookie(w, expiredCookie(h.sessionCookieName(), "/", h.SecureCookie))
	w.WriteHeader(http.StatusNoContent)
}

// Refresh renews the current WYRDCOIN session without contacting Discord or
// persisting any Discord OAuth credentials.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil || h.Sessions == nil {
		h.WriteError(w, fmt.Errorf("auth session store is not initialized"))
		return
	}
	token, err := auth.RequestSessionToken(r, h.sessionCookieName())
	if err != nil {
		h.WriteError(w, err)
		return
	}
	user, ok := h.Sessions.Get(token)
	if !ok {
		h.WriteError(w, apperrors.New("authenticated session is required", http.StatusUnauthorized))
		return
	}
	if !h.Sessions.Delete(token) {
		h.WriteError(w, apperrors.New("authenticated session is no longer valid", http.StatusUnauthorized))
		return
	}
	user, err = h.Sessions.Create(user, h.sessionTTL())
	if err != nil {
		http.SetCookie(w, expiredCookie(h.sessionCookieName(), "/", h.SecureCookie))
		h.WriteError(w, err)
		return
	}
	h.setSessionCookie(w, user)
	h.WriteJSON(w, http.StatusOK, authResponse{User: publicUser(user), ExpiresAt: user.TokenExpiry})
}

func (h *AuthHandler) valid(w http.ResponseWriter) bool {
	if h == nil || h.OAuth == nil || h.Sessions == nil || h.Users == nil {
		(BaseHandler{}).WriteError(w, fmt.Errorf("auth handler is not initialized"))
		return false
	}
	return true
}

func (h *AuthHandler) stateCookieName() string {
	if h != nil && h.StateCookieName != "" {
		return h.StateCookieName
	}
	return oauthStateCookie
}

func (h *AuthHandler) sessionCookieName() string {
	if h != nil && h.SessionCookieName != "" {
		return h.SessionCookieName
	}
	return auth.DefaultSessionCookieName
}

func (h *AuthHandler) sessionTTL() time.Duration {
	if h.SessionTTL <= 0 {
		return defaultSessionTTL
	}
	return h.SessionTTL
}

func (h *AuthHandler) setSessionCookie(w http.ResponseWriter, user models.DiscordUser) {
	http.SetCookie(w, &http.Cookie{Name: h.sessionCookieName(), Value: user.SessionToken, Path: "/", Expires: user.TokenExpiry, MaxAge: int(time.Until(user.TokenExpiry).Seconds()), HttpOnly: true, Secure: h.SecureCookie, SameSite: http.SameSiteLaxMode})
}

type authResponse struct {
	User      publicDiscordUser `json:"user"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// SessionUser returns the currently authenticated Discord profile without
// exposing session credentials. The endpoint supports local OAuth smoke tests
// and client-side login checks.
func (h *AuthHandler) SessionUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil || h.Sessions == nil {
		h.WriteError(w, fmt.Errorf("auth session store is not initialized"))
		return
	}
	token, err := auth.RequestSessionToken(r, h.sessionCookieName())
	if err != nil {
		h.WriteError(w, err)
		return
	}
	user, ok := h.Sessions.Get(token)
	if !ok {
		h.WriteError(w, apperrors.New("authenticated session is required", http.StatusUnauthorized))
		return
	}
	h.WriteJSON(w, http.StatusOK, authResponse{User: publicUser(user), ExpiresAt: user.TokenExpiry})
}

type publicDiscordUser struct {
	DiscordID string `json:"discord_id"`
	Username  string `json:"username"`
	Verified  bool   `json:"verified"`
}

func publicUser(user models.DiscordUser) publicDiscordUser {
	return publicDiscordUser{DiscordID: user.DiscordID, Username: user.Username, Verified: user.Verified}
}

func expiredCookie(name, path string, secure bool) *http.Cookie {
	return &http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, Expires: time.Unix(1, 0), HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode}
}
