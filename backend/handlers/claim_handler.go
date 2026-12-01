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

type claimSubmitter interface {
	SubmitPreparedClaim(context.Context, int64, string, string, string, string) (string, error)
}

// PrepareClaim returns an unsigned, account-scoped intent.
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

// SubmitClaim publishes only the server-prepared block with caller-provided signature and work.
func (h *TransferHandler) SubmitClaim(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	var payload struct {
		ClaimID   string `json:"claim_id"`
		Signature string `json:"signature"`
		Work      string `json:"work"`
	}
	if err := h.decodeTransferJSON(w, r, &payload); err != nil {
		h.writeTransferDecodeError(w, err)
		return
	}
	claims, ok := h.Transfers.(claimSubmitter)
	if !ok {
		h.WriteError(w, apperrors.New("claim submission is unavailable", http.StatusServiceUnavailable))
		return
	}
	hash, err := claims.SubmitPreparedClaim(r.Context(), userID, r.PathValue("accountId"), payload.ClaimID, payload.Signature, payload.Work)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrInvalidClaimSubmission), errors.Is(err, services.ErrClaimRejected):
			err = apperrors.New(err.Error(), http.StatusBadRequest)
		case errors.Is(err, services.ErrClaimAccountNotOwned):
			err = apperrors.New(err.Error(), http.StatusNotFound)
		case errors.Is(err, services.ErrClaimIntentUnavailable), errors.Is(err, blockchain.ErrIncomingUnavailable):
			err = apperrors.New(err.Error(), http.StatusConflict)
		}
		h.WriteError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.WriteJSON(w, http.StatusOK, struct {
		Hash string `json:"hash"`
	}{Hash: hash})
}
