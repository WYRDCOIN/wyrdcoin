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
	GetWalletFunds(ctx context.Context, userID int64) (services.WalletFunds, error)
	GetIncoming(ctx context.Context, userID int64, account string, count int, offset uint32) ([]blockchain.IncomingTransfer, error)
	GetWalletInfo(ctx context.Context, userID int64) (*services.WalletInfo, error)
	GetTransactionHistory(ctx context.Context, userID int64, count int, next string) (*blockchain.AccountHistory, error)
}

type walletUserIDContextKey struct{}

// WithWalletUserID attaches a persistent application user ID to an authenticated
// request. Route setup provides this context after resolving the Discord session.
func WithWalletUserID(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, walletUserIDContextKey{}, userID)
}

// WalletUserID returns the persistent application user ID attached by
// WithWalletUserID. It reports false when the context carries no user.
func WalletUserID(ctx context.Context) (int64, bool) {
	if ctx == nil {
		return 0, false
	}
	userID, ok := ctx.Value(walletUserIDContextKey{}).(int64)
	return userID, ok && userID > 0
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

type walletHistoryEntry struct {
	Account   string `json:"account"`
	Amount    string `json:"amount"`
	Timestamp string `json:"timestamp"`
	Confirmed string `json:"confirmed"`
}

// Overview returns the authenticated user's accounts and funds. The
// current service provides one account; the slice preserves the multi-account API shape.
func (h *WalletHandler) Overview(w http.ResponseWriter, r *http.Request) {
	if !h.requireGet(w, r) || !h.valid(w) {
		return
	}
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	funds, err := h.Wallet.GetWalletFunds(r.Context(), userID)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Accounts []services.WalletFunds `json:"accounts"`
	}{Accounts: []services.WalletFunds{funds}})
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
	count, err := walletPageCount(r)
	if err != nil {
		h.WriteError(w, err)
		return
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

func walletPageCount(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("count"))
	if raw == "" {
		return defaultWalletHistoryCount, nil
	}
	count, err := strconv.Atoi(raw)
	if err != nil || count <= 0 || count > maxWalletHistoryCount {
		return 0, apperrors.New("count must be an integer between 1 and 100", http.StatusBadRequest)
	}
	return count, nil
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
