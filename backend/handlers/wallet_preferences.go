package handlers

import (
	"encoding/json"
	"io"
	"net/http"

	apperrors "github.com/wyrdcoin/backend/internal/errors"
)

func (h *EnrollmentHandler) Preferences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := r.Context().Value(walletUserIDContextKey{}).(int64)
	if !ok || userID <= 0 {
		h.WriteError(w, apperrors.New("authentication required", http.StatusUnauthorized))
		return
	}
	if r.Method == http.MethodGet {
		enabled, err := h.Enrollment.AutoClaimPreference(r.Context(), userID)
		if err != nil {
			h.WriteError(w, err)
			return
		}
		h.WriteJSON(w, http.StatusOK, struct {
			AutoClaim bool `json:"auto_claim"`
		}{enabled})
		return
	}
	var request struct {
		AutoClaim *bool `json:"auto_claim"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || request.AutoClaim == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		h.WriteError(w, apperrors.New("invalid wallet preference", http.StatusBadRequest))
		return
	}
	if err := h.Enrollment.SetAutoClaimPreference(r.Context(), userID, *request.AutoClaim); err != nil {
		h.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
