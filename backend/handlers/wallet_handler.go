package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/wyrdcoin/backend/internal/blockchain"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/services"
	"github.com/wyrdcoin/backend/middleware"
)

const (
	defaultWalletHistoryCount = 20
	maxWalletHistoryCount     = 100
)

// WalletOperations defines the read-only wallet operations exposed by this handler.
type WalletOperations interface {
	GetWalletInfo(ctx context.Context, userID int64) (*services.WalletInfo, error)
	GetTransactionHistory(ctx context.Context, userID int64, count int, next string) (*blockchain.AccountHistory, error)
}

type walletUserIDContextKey struct{}

// WithWalletUserID attaches a persistent application user ID to an authenticated
// request. Route setup provides this context after resolving the Discord session.
func WithWalletUserID(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, walletUserIDContextKey{}, userID)
}

// WalletHandler serves authenticated wallet read endpoints.
type WalletHandler struct {
	BaseHandler
	Wallet WalletOperations
}

// NewWalletHandler creates a wallet handler backed by a wallet service.
func NewWalletHandler(wallet WalletOperations) *WalletHandler {
	return &WalletHandler{Wallet: wallet}
}

type walletAccount struct {
	ID      string `json:"id"`
	Balance string `json:"balance"`
}

type walletHistoryEntry struct {
	Account   string `json:"account"`
	Amount    string `json:"amount"`
	Timestamp string `json:"timestamp"`
	Confirmed string `json:"confirmed"`
}

// Overview returns the authenticated user's Nano accounts and balances. The
// current service provides one account; the slice preserves the multi-account API shape.
func (h *WalletHandler) Overview(w http.ResponseWriter, r *http.Request) {
	if !h.requireGet(w, r) || !h.valid(w) {
		return
	}
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	info, err := h.Wallet.GetWalletInfo(r.Context(), userID)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	if info == nil || info.AccountInfo == nil {
		h.WriteError(w, fmt.Errorf("wallet overview is unavailable"))
		return
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Accounts []walletAccount `json:"accounts"`
	}{Accounts: []walletAccount{{ID: info.Account, Balance: info.Balance}}})
}

// History returns the authenticated user's on-chain history. Pagination uses
// count (default 20, maximum 100) and Nano's previous-block hash as the next-page cursor.
// The requested address must match an account owned by the authenticated user.
func (h *WalletHandler) History(w http.ResponseWriter, r *http.Request) {
	if !h.requireGet(w, r) || !h.valid(w) {
		return
	}
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	count := defaultWalletHistoryCount
	if rawCount := strings.TrimSpace(r.URL.Query().Get("count")); rawCount != "" {
		parsed, err := strconv.Atoi(rawCount)
		if err != nil || parsed <= 0 || parsed > maxWalletHistoryCount {
			h.WriteError(w, apperrors.New("count must be an integer between 1 and 100", http.StatusBadRequest))
			return
		}
		count = parsed
	}
	requestedAccount := strings.TrimSpace(r.PathValue("accountId"))
	if requestedAccount == "" {
		h.WriteError(w, apperrors.New("account ID is required", http.StatusBadRequest))
		return
	}
	next := strings.TrimSpace(r.URL.Query().Get("next"))
	info, err := h.Wallet.GetWalletInfo(r.Context(), userID)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	if info == nil {
		h.WriteError(w, fmt.Errorf("wallet history is unavailable"))
		return
	}
	if requestedAccount != info.Account {
		h.WriteError(w, apperrors.New("account not found", http.StatusNotFound))
		return
	}
	history, err := h.Wallet.GetTransactionHistory(r.Context(), userID, count, next)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	if history == nil {
		h.WriteError(w, fmt.Errorf("wallet history is unavailable"))
		return
	}
	entries := history.Entries
	if next != "" && len(entries) > 0 && strings.EqualFold(entries[0].Hash, next) {
		entries = entries[1:]
	}
	responseEntries := make([]walletHistoryEntry, 0, len(entries))
	for _, entry := range entries {
		responseEntries = append(responseEntries, walletHistoryEntry{
			Account:   entry.Account,
			Amount:    entry.Amount,
			Timestamp: entry.LocalTimestamp,
			Confirmed: entry.Confirmed,
		})
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Account string               `json:"account"`
		History []walletHistoryEntry `json:"history"`
		Next    string               `json:"next"`
	}{Account: info.Account, History: responseEntries, Next: history.Offset})
}

func (h *WalletHandler) requireGet(w http.ResponseWriter, r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return false
	}
	return true
}

func (h *WalletHandler) valid(w http.ResponseWriter) bool {
	if h == nil || h.Wallet == nil {
		(BaseHandler{}).WriteError(w, fmt.Errorf("wallet handler is not initialized"))
		return false
	}
	return true
}

func (h *WalletHandler) authenticatedUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if _, ok := middleware.AuthenticatedUser(r.Context()); !ok {
		h.WriteError(w, apperrors.New("authentication required", http.StatusUnauthorized))
		return 0, false
	}
	userID, ok := r.Context().Value(walletUserIDContextKey{}).(int64)
	if !ok || userID <= 0 {
		h.WriteError(w, apperrors.New("authenticated user is not registered", http.StatusUnauthorized))
		return 0, false
	}
	return userID, true
}
