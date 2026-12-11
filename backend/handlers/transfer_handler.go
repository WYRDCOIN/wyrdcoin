package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"net/http"
	"regexp"
	"strings"

	"github.com/wyrdcoin/backend/internal/blockchain"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/services"
	"github.com/wyrdcoin/backend/middleware"
)

const maxTransferRequestBytes = 64 << 10

var sendRequestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func isSendRequestID(id string) bool { return sendRequestIDPattern.MatchString(id) }

// TransferOperations defines the transaction operation exposed by this handler.
type TransferOperations interface {
	PrepareTransfer(ctx context.Context, userID int64, account string, request services.TransferRequest) (*services.TransferTemplate, error)
	SubmitPreparedTransfer(ctx context.Context, userID int64, account, transferID, signature, work string) (string, error)
}

type RepresentativeChangeOperations interface {
	GetRepresentativeStatus(ctx context.Context, userID int64, account string) (*services.RepresentativeStatus, error)
	PrepareRepresentativeChange(ctx context.Context, userID int64, account, representative string) (*services.RepresentativeChangeTemplate, error)
	SubmitRepresentativeChange(ctx context.Context, userID int64, account, changeID, signature, work string) (string, error)
}

var _ RepresentativeChangeOperations = (*services.TransferService)(nil)

// TransferHandler accepts wallet block intents and caller-signed Nano blocks.
// It never receives or handles private keys.
type TransferHandler struct {
	BaseHandler
	Transfers             TransferOperations
	RepresentativeChanges RepresentativeChangeOperations
	SendRequests          *services.SendRequestTracker
}

// NewTransferHandler creates a transfer handler backed by transfer operations.
func NewTransferHandler(transfers TransferOperations) *TransferHandler {
	handler := &TransferHandler{Transfers: transfers}
	handler.RepresentativeChanges, _ = transfers.(RepresentativeChangeOperations)
	return handler
}

type transferPreparePayload struct {
	Recipient string `json:"recipient"`
	Amount    string `json:"amount"`
}

type transferSubmitPayload struct {
	TransferID    string `json:"transfer_id"`
	Signature     string `json:"signature"`
	Work          string `json:"work"`
	SendRequestID string `json:"send_request_id,omitempty"`
}

// SendRequestEvents streams the short-lived submit result for an opaque request ID.
func (h *TransferHandler) SendRequestEvents(w http.ResponseWriter, r *http.Request) {
	if r == nil || r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h == nil || h.SendRequests == nil {
		http.Error(w, "not configured", http.StatusServiceUnavailable)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	subscription, err := h.SendRequests.Subscribe(r.PathValue("sendRequestID"))
	if err != nil {
		http.Error(w, "send request unavailable", http.StatusServiceUnavailable)
		return
	}
	defer subscription.Close()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush() // establish the stream only after the ID is registered
	status, err := subscription.Wait(r.Context())
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: {\"status\":\"%s\"}\n\n", status, status)
	flusher.Flush()
}

// Prepare validates intent, generates node work, and returns an unsigned block template.
func (h *TransferHandler) Prepare(w http.ResponseWriter, r *http.Request) {
	if r == nil || r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil {
		h.WriteError(w, fmt.Errorf("transfer handler is not initialized"))
		return
	}
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.WriteError(w, apperrors.New("account ID is required", http.StatusBadRequest))
		return
	}
	var payload transferPreparePayload
	if err := h.decodeTransferJSON(w, r, &payload); err != nil {
		h.writeTransferDecodeError(w, err)
		return
	}
	payload.Recipient = strings.TrimSpace(payload.Recipient)
	payload.Amount = strings.TrimSpace(payload.Amount)
	if h.Transfers == nil {
		h.WriteError(w, fmt.Errorf("transfer handler is not initialized"))
		return
	}
	if payload.Recipient == "" {
		h.WriteError(w, apperrors.New("recipient is required", http.StatusBadRequest))
		return
	}
	if payload.Amount == "" {
		h.WriteError(w, apperrors.New("amount is required", http.StatusBadRequest))
		return
	}
	if err := blockchain.ValidateAccountAddress(payload.Recipient); err != nil {
		h.WriteError(w, apperrors.New("invalid recipient account address", http.StatusBadRequest))
		return
	}
	template, err := h.Transfers.PrepareTransfer(r.Context(), userID, accountID, services.TransferRequest{Recipient: payload.Recipient, Amount: payload.Amount})
	if err != nil {
		h.writeTransferServiceError(w, err)
		return
	}
	if template == nil {
		h.WriteError(w, fmt.Errorf("transfer preparation returned no template"))
		return
	}
	h.WriteJSON(w, http.StatusOK, template)
}

// Transfer submits the client signature and work for a previously prepared intent.
func (h *TransferHandler) Transfer(w http.ResponseWriter, r *http.Request) {
	if r == nil || r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		h.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
		return
	}
	if h == nil {
		h.WriteError(w, fmt.Errorf("transfer handler is not initialized"))
		return
	}
	userID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.WriteError(w, apperrors.New("account ID is required", http.StatusBadRequest))
		return
	}
	var payload transferSubmitPayload
	if err := h.decodeTransferJSON(w, r, &payload); err != nil {
		h.writeTransferDecodeError(w, err)
		return
	}
	if h.Transfers == nil {
		h.WriteError(w, fmt.Errorf("transfer handler is not initialized"))
		return
	}
	if payload.SendRequestID != "" && (len(payload.SendRequestID) > 128 || strings.TrimSpace(payload.SendRequestID) != payload.SendRequestID || !isSendRequestID(payload.SendRequestID)) {
		h.WriteError(w, apperrors.New("send_request_id is invalid", http.StatusBadRequest))
		return
	}
	if strings.TrimSpace(payload.TransferID) == "" || strings.TrimSpace(payload.Signature) == "" || strings.TrimSpace(payload.Work) == "" {
		h.WriteError(w, apperrors.New("transfer_id, signature, and work are required", http.StatusBadRequest))
		return
	}
	hash, err := h.Transfers.SubmitPreparedTransfer(r.Context(), userID, accountID, payload.TransferID, payload.Signature, payload.Work)
	if err != nil {
		if payload.SendRequestID != "" {
			h.SendRequests.Finish(payload.SendRequestID, "rejected")
		}
		h.writeTransferServiceError(w, err)
		return
	}
	if payload.SendRequestID != "" {
		h.SendRequests.Finish(payload.SendRequestID, "submitted")
	}
	h.WriteJSON(w, http.StatusOK, struct {
		Hash string `json:"hash"`
	}{Hash: hash})
}

func (h *TransferHandler) decodeTransferJSON(w http.ResponseWriter, r *http.Request, payload any) error {
	if r.Body == nil {
		return fmt.Errorf("request body is required")
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTransferRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(payload); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("request body contains multiple JSON values")
		}
		return err
	}
	return nil
}

func (h *TransferHandler) writeTransferServiceError(w http.ResponseWriter, err error) {
	if errors.Is(err, services.ErrSenderUnopened) {
		h.WriteError(w, apperrors.New(services.ErrSenderUnopened.Error(), http.StatusBadRequest))
		return
	}
	if errors.Is(err, services.ErrTransferIntentUnavailable) {
		h.WriteError(w, apperrors.New("transfer intent is invalid, expired, or already used", http.StatusConflict))
		return
	}
	if isTransferInputError(err) {
		h.WriteError(w, apperrors.New(err.Error(), http.StatusBadRequest))
		return
	}
	h.WriteError(w, err)
}

func (h *TransferHandler) authenticatedUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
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

func (h *TransferHandler) writeTransferDecodeError(w http.ResponseWriter, err error) {
	if err.Error() == "request body is required" {
		h.WriteError(w, apperrors.New("request body is required", http.StatusBadRequest))
		return
	}
	var maxBytesError *http.MaxBytesError
	if errors.As(err, &maxBytesError) {
		h.WriteError(w, apperrors.New("request body is too large", http.StatusRequestEntityTooLarge))
		return
	}
	h.WriteError(w, apperrors.New("invalid JSON request body", http.StatusBadRequest))
}

func isTransferInputError(err error) bool {
	message := strings.ToLower(err.Error())
	for _, part := range []string{
		"invalid recipient", "amount must be", "insufficient balance", "account does not belong",
		"transfer intent is stale", "nano account", "user id must be",
	} {
		if strings.Contains(message, part) {
			return true
		}
	}
	return false
}
