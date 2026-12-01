package handlers

import (
	"encoding/json"
	"net/http"

	apperrors "github.com/wrydcoin/backend/internal/errors"
)

// BaseHandler provides shared JSON response helpers for HTTP handlers.
type BaseHandler struct{}

// WriteJSON writes value as a JSON response with the supplied HTTP status.
func (BaseHandler) WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// WriteError writes err as a safe JSON error response.
func (BaseHandler) WriteError(w http.ResponseWriter, err error) {
	apperrors.WriteHTTP(w, err)
}
