package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/wyrdcoin/backend/internal/blockchain"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/services"
)

type claimPreparer interface {
	PrepareClaim(context.Context, int64, string, string) (*services.ClaimTemplate, error)
}

// PrepareClaim exposes preparation only. There is no claim publishing endpoint.
func (h *TransferHandler) PrepareClaim(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	var payload struct {
		Reference string `json:"reference"`
	}
	if err := h.decodeTransferJSON(w, r, &payload); err != nil {
		h.writeTransferDecodeError(w, err)
		return
	}
	claims, ok := h.Transfers.(claimPreparer)
	if !ok {
		h.WriteError(w, apperrors.New("claim preparation is unavailable", http.StatusServiceUnavailable))
		return
	}
	template, err := claims.PrepareClaim(r.Context(), userID, r.PathValue("accountId"), payload.Reference)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrInvalidClaimSource):
			err = apperrors.New(err.Error(), http.StatusBadRequest)
		case errors.Is(err, services.ErrClaimAccountNotOwned):
			err = apperrors.New(err.Error(), http.StatusNotFound)
		case errors.Is(err, blockchain.ErrIncomingUnavailable):
			err = apperrors.New(err.Error(), http.StatusConflict)
		}
		h.WriteError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.WriteJSON(w, http.StatusOK, template)
}
