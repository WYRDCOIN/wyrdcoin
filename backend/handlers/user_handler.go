package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/models"
	"github.com/wyrdcoin/backend/internal/services"
)

// UserLookup finds application users by their Discord account ID.
type UserLookup interface {
	GetUserByDiscordID(ctx context.Context, discordID string) (models.User, error)
}

// UserFundsSource provides the confirmed funds of a registered user's
// account. WalletService satisfies this interface.
type UserFundsSource interface {
	GetWalletFunds(ctx context.Context, userID int64) (services.WalletFunds, error)
}

// UserHandler serves public user lookup endpoints. It exposes only the
// public account address and, when a funds source is configured, the
// public ledger balance of that account; no other user fields are returned.
type UserHandler struct {
	BaseHandler
	Users UserLookup
	Funds UserFundsSource
}

// NewUserHandler creates a user handler backed by a user store.
func NewUserHandler(users UserLookup) *UserHandler {
	return &UserHandler{Users: users}
}

// NewUserHandlerWithBalance creates a user handler that can also answer
// public balance queries using the supplied funds source.
func NewUserHandlerWithBalance(users UserLookup, funds UserFundsSource) *UserHandler {
	return &UserHandler{Users: users, Funds: funds}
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
	_, account, ok := h.resolveAccount(w, r, discordID)
	if !ok {
		return
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Account string `json:"account"`
	}{Account: account})
}

// Balance returns the public confirmed balance of a Discord user's account.
// Balances are public ledger data (see docs/BALANCE_PRIVACY.md); this route
// exists so the Discord bot can answer balance queries for the invoking user
// without direct node access. Only the account address and raw-unit amounts
// are returned, and no other user fields are exposed. Unknown users, users
// without an assigned account, and users without a funds source return 404
// and 503 respectively.
func (h *UserHandler) Balance(w http.ResponseWriter, r *http.Request) {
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
	user, account, ok := h.resolveAccount(w, r, discordID)
	if !ok {
		return
	}
	if h.Funds == nil {
		h.WriteError(w, apperrors.New("balance source is not configured", http.StatusServiceUnavailable))
		return
	}
	funds, err := h.Funds.GetWalletFunds(r.Context(), user.ID)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Account  string `json:"account"`
		Balance  string `json:"balance"`
		Incoming string `json:"incoming"`
		Total    string `json:"total"`
	}{Account: account, Balance: funds.Balance, Incoming: funds.Incoming, Total: funds.Total})
}

// resolveAccount looks up the registered account for a Discord user ID and
// reports whether the handler should continue. It writes the error response
// itself.
func (h *UserHandler) resolveAccount(w http.ResponseWriter, r *http.Request, discordID string) (models.User, string, bool) {
	if h.Users == nil {
		h.WriteError(w, apperrors.New("user store is not configured", http.StatusServiceUnavailable))
		return models.User{}, "", false
	}
	user, err := h.Users.GetUserByDiscordID(r.Context(), discordID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.WriteError(w, apperrors.New("user not found", http.StatusNotFound))
			return models.User{}, "", false
		}
		h.WriteError(w, err)
		return models.User{}, "", false
	}
	account := strings.TrimSpace(user.NanoAccount)
	if account == "" {
		h.WriteError(w, apperrors.New("user has no account", http.StatusNotFound))
		return models.User{}, "", false
	}
	return user, account, true
}
