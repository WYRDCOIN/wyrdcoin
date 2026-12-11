package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/wyrdcoin/backend/internal/blockchain"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/services"
)

type representativeChangePreparePayload struct {
	Representative string `json:"representative"`
}

type representativeChangeSubmitPayload struct {
	ChangeID  string `json:"change_id"`
	Signature string `json:"signature"`
	Work      string `json:"work"`
}

// GetRepresentativeStatus returns the signed-in user's current and configured
// default representatives. The default is empty when the network has none.
func (h *TransferHandler) GetRepresentativeStatus(w http.ResponseWriter, r *http.Request) {
	if r == nil || r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil || h.RepresentativeChanges == nil {
		h.WriteError(w, apperrors.New("representative changes are not configured", http.StatusServiceUnavailable))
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
	status, err := h.RepresentativeChanges.GetRepresentativeStatus(r.Context(), userID, account)
	if err != nil {
		h.writeRepresentativeChangeError(w, err)
		return
	}
	if status == nil {
		h.WriteError(w, fmt.Errorf("representative status returned no result"))
		return
	}
	h.WriteJSON(w, http.StatusOK, status)
}

// PrepareRepresentativeChange returns a short-lived unsigned template for the
// authenticated account to change its representative.
func (h *TransferHandler) PrepareRepresentativeChange(w http.ResponseWriter, r *http.Request) {
	if r == nil || r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil || h.RepresentativeChanges == nil {
		h.WriteError(w, apperrors.New("representative changes are not configured", http.StatusServiceUnavailable))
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
	var payload representativeChangePreparePayload
	if err := h.decodeTransferJSON(w, r, &payload); err != nil {
		h.writeTransferDecodeError(w, err)
		return
	}
	payload.Representative = strings.TrimSpace(payload.Representative)
	if payload.Representative == "" {
		h.WriteError(w, apperrors.New("representative is required", http.StatusBadRequest))
		return
	}
	if err := blockchain.ValidateAccountAddress(payload.Representative); err != nil {
		h.WriteError(w, apperrors.New("invalid representative account address", http.StatusBadRequest))
		return
	}
	template, err := h.RepresentativeChanges.PrepareRepresentativeChange(r.Context(), userID, account, payload.Representative)
	if err != nil {
		h.writeRepresentativeChangeError(w, err)
		return
	}
	if template == nil {
		h.WriteError(w, fmt.Errorf("representative change preparation returned no template"))
		return
	}
	h.WriteJSON(w, http.StatusOK, template)
}

// ChangeRepresentative submits a caller-signed block for a prepared change.
func (h *TransferHandler) ChangeRepresentative(w http.ResponseWriter, r *http.Request) {
	if r == nil || r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil || h.RepresentativeChanges == nil {
		h.WriteError(w, apperrors.New("representative changes are not configured", http.StatusServiceUnavailable))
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
	var payload representativeChangeSubmitPayload
	if err := h.decodeTransferJSON(w, r, &payload); err != nil {
		h.writeTransferDecodeError(w, err)
		return
	}
	payload.ChangeID = strings.TrimSpace(payload.ChangeID)
	payload.Signature = strings.TrimSpace(payload.Signature)
	payload.Work = strings.TrimSpace(payload.Work)
	if payload.ChangeID == "" || payload.Signature == "" || payload.Work == "" {
		h.WriteError(w, apperrors.New("change_id, signature, and work are required", http.StatusBadRequest))
		return
	}
	hash, err := h.RepresentativeChanges.SubmitRepresentativeChange(r.Context(), userID, account, payload.ChangeID, payload.Signature, payload.Work)
	if err != nil {
		h.writeRepresentativeChangeError(w, err)
		return
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Hash string `json:"hash"`
	}{Hash: hash})
}

func (h *TransferHandler) writeRepresentativeChangeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, services.ErrRepresentativeChangeAccountNotOwned):
		h.WriteError(w, apperrors.New("account not found", http.StatusNotFound))
	case errors.Is(err, services.ErrRepresentativeChangeIntentUnavailable):
		h.WriteError(w, apperrors.New("representative change intent is invalid, expired, used, or stale", http.StatusConflict))
	case errors.Is(err, services.ErrRepresentativeChangeAccountUnopened),
		errors.Is(err, services.ErrRepresentativeUnchanged),
		errors.Is(err, services.ErrRepresentativeChangeRejected),
		errors.Is(err, services.ErrInvalidRepresentativeChangeSubmission),
		isRepresentativeChangeInputError(err):
		h.WriteError(w, apperrors.New(err.Error(), http.StatusBadRequest))
	default:
		h.WriteError(w, err)
	}
}

func isRepresentativeChangeInputError(err error) bool {
	message := strings.ToLower(err.Error())
	for _, part := range []string{"invalid representative", "account does not belong", "user ID", "account ID"} {
		if strings.Contains(message, strings.ToLower(part)) {
			return true
		}
	}
	return false
}
