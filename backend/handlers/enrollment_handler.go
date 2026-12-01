package handlers

import (
	"encoding/json"
	"io"
	"net/http"

	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/services"
)

// EnrollmentHandler accepts public proofs and opaque encrypted backups only.
type EnrollmentHandler struct {
	BaseHandler
	Enrollment *services.WalletEnrollment
}

func (h *EnrollmentHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := r.Context().Value(walletUserIDContextKey{}).(int64)
	if !ok || userID <= 0 {
		h.WriteError(w, apperrors.New("authentication required", http.StatusUnauthorized))
		return
	}
	if r.Method == http.MethodGet {
		status, err := h.Enrollment.Status(r.Context(), userID)
		if err != nil {
			h.WriteError(w, err)
			return
		}
		h.WriteJSON(w, http.StatusOK, status)
		return
	}

	const maxEnrollmentBytes = 2048
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEnrollmentBytes))
	decoder.DisallowUnknownFields()
	var request services.EnrollmentRequest
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		h.WriteError(w, apperrors.New("invalid enrollment request", http.StatusBadRequest))
		return
	}
	if err := h.Enrollment.Complete(r.Context(), userID, request); err != nil {
		h.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *EnrollmentHandler) Challenge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := r.Context().Value(walletUserIDContextKey{}).(int64)
	if !ok || userID <= 0 {
		h.WriteError(w, apperrors.New("authentication required", http.StatusUnauthorized))
		return
	}
	challenge, err := h.Enrollment.Issue(r.Context(), userID)
	if err != nil {
		h.WriteError(w, err)
		return
	}
	h.WriteJSON(w, http.StatusOK, challenge)
}
