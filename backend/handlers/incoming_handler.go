package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/wyrdcoin/backend/internal/blockchain"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
)

// Incoming returns an account's confirmed unclaimed transfers, separate from history.
func (h *WalletHandler) Incoming(w http.ResponseWriter, r *http.Request) {
	if !h.requireGet(w, r) || !h.valid(w) {
		return
	}
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	account := strings.TrimSpace(r.PathValue("accountId"))
	if account == "" {
		h.WriteError(w, apperrors.New("account ID is required", http.StatusBadRequest))
		return
	}
	count, err := walletPageCount(r)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	var offset uint64
	if cursor := r.URL.Query().Get("next"); cursor != "" {
		offset, err = strconv.ParseUint(cursor, 10, 32)
		if err != nil || offset == 0 {
			h.WriteError(w, apperrors.New("invalid incoming cursor", http.StatusBadRequest))
			return
		}
	}
	entries, err := h.Wallet.GetIncoming(r.Context(), userID, account, count+1, uint32(offset))
	if err != nil {
		h.WriteError(w, err)
		return
	}
	next := ""
	if len(entries) > count {
		if offset+uint64(count) <= uint64(^uint32(0)) {
			next = strconv.FormatUint(offset+uint64(count), 10)
		}
		entries = entries[:count]
	}
	if entries == nil {
		entries = []blockchain.IncomingTransfer{}
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Account  string                        `json:"account"`
		Incoming []blockchain.IncomingTransfer `json:"incoming"`
		Next     string                        `json:"next"`
	}{Account: account, Incoming: entries, Next: next})
}
