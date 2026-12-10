package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/models"
)

// UserLookup finds application users by their Discord account ID.
type UserLookup interface {
	GetUserByDiscordID(ctx context.Context, discordID string) (models.User, error)
}

// UserHandler serves public user lookup endpoints. It exposes only the public
// account address; no other user fields are returned.
type UserHandler struct {
	BaseHandler
	Users UserLookup
}

// NewUserHandler creates a user handler backed by a user store.
func NewUserHandler(users UserLookup) *UserHandler {
	return &UserHandler{Users: users}
}

// AccountAddress returns the public account address for a Discord user ID.
// Unknown users and users without an assigned account return 404.
func (h *UserHandler) AccountAddress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	discordID := strings.TrimSpace(r.PathValue("discordId"))
	if discordID == "" {
		h.WriteError(w, apperrors.New("Discord user ID is required", http.StatusBadRequest))
		return
	}
	if h.Users == nil {
		h.WriteError(w, apperrors.New("user store is not configured", http.StatusServiceUnavailable))
		return
	}
	user, err := h.Users.GetUserByDiscordID(r.Context(), discordID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.WriteError(w, apperrors.New("user not found", http.StatusNotFound))
			return
		}
		h.WriteError(w, err)
		return
	}
	account := strings.TrimSpace(user.NanoAccount)
	if account == "" {
		h.WriteError(w, apperrors.New("user has no account", http.StatusNotFound))
		return
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Account string `json:"account"`
	}{Account: account})
}