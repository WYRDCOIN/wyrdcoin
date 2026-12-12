package services

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// pendingTypeOrder ranks pending request types for deterministic ordering.
var pendingTypeOrder = map[string]int{"transfer": 0, "claim": 1}

// sortPendingRequests orders pending requests deterministically: transfers
// before claims, each group by expiry.
func sortPendingRequests(pending []PendingRequest) {
	sort.SliceStable(pending, func(i, j int) bool {
		if pendingTypeOrder[pending[i].Type] != pendingTypeOrder[pending[j].Type] {
			return pendingTypeOrder[pending[i].Type] < pendingTypeOrder[pending[j].Type]
		}
		return pending[i].ExpiresAt.Before(pending[j].ExpiresAt)
	})
}

// PendingRequest summarizes a prepared but not yet submitted transfer or
// claim intent for the live-update stream. It never exposes intent tokens or
// hashes; only fields the preparing client already knows are included.
type PendingRequest struct {
	Type            string    `json:"type"` // "transfer" or "claim"
	Account         string    `json:"account"`
	Recipient       string    `json:"recipient,omitempty"`
	SourceReference string    `json:"source_reference,omitempty"`
	Amount          string    `json:"amount"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// pendingKey identifies the ledger action a pending intent represents.
// Repeated prepares for the same action must not surface twice on the
// dashboard, so pending requests are keyed by account, kind, and target.
type pendingKey struct {
	account string
	kind    string
	target  string
}

// pendingKeyFor returns the deduplication key of one pending request, or nil
// when the request has no stable target (defensive: never drop entries).
func pendingKeyFor(request PendingRequest) *pendingKey {
	account := strings.ToLower(strings.TrimSpace(request.Account))
	if account == "" {
		return nil
	}
	switch request.Type {
	case "transfer":
		recipient := strings.ToLower(strings.TrimSpace(request.Recipient))
		if recipient == "" {
			return nil
		}
		return &pendingKey{account: account, kind: request.Type, target: recipient}
	case "claim":
		reference := strings.ToUpper(strings.TrimSpace(request.SourceReference))
		if reference == "" {
			return nil
		}
		return &pendingKey{account: account, kind: request.Type, target: reference}
	}
	return nil
}

// dedupePendingRequests collapses intents that describe the same ledger
// action, keeping the one with the latest expiry (the newest prepare wins)
// while preserving the order of first appearance. Repeats arise when a
// client prepares again after a page reload, an interrupted flow, or a lost
// submission response, so the dashboard never shows the same pending transfer
// or claim twice.
func dedupePendingRequests(pending []PendingRequest) []PendingRequest {
	if len(pending) < 2 {
		return pending
	}
	latest := make(map[pendingKey]PendingRequest, len(pending))
	seen := make(map[pendingKey]int, len(pending))
	kept := make([]PendingRequest, 0, len(pending))
	for _, request := range pending {
		key := pendingKeyFor(request)
		if key == nil {
			kept = append(kept, request)
			continue
		}
		if first, ok := seen[*key]; ok {
			if request.ExpiresAt.After(latest[*key].ExpiresAt) {
				kept[first] = request
			}
			continue
		}
		seen[*key] = len(kept)
		kept = append(kept, request)
		latest[*key] = request
	}
	return kept
}

// ListPendingRequests returns the user's unexpired, unconsumed transfer and
// claim intents, transfers first and each group ordered by expiry. Expired
// rows are filtered out so the list matches what submission can still use.
// Duplicate intents for the same action are collapsed to the newest one.
func (s *TransferService) ListPendingRequests(ctx context.Context, userID int64) ([]PendingRequest, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if userID <= 0 {
		return nil, fmt.Errorf("user ID must be positive")
	}
	database := s.usersDatabase()
	if database == nil {
		return nil, fmt.Errorf("transfer intent storage is unavailable")
	}
	now := time.Now().UTC()
	pending := make([]PendingRequest, 0, 2)
	rows, err := database.QueryContext(ctx, `SELECT account, recipient, amount, expires_at FROM transfer_intents
		WHERE user_id = ? AND consumed_at IS NULL`, userID)
	if err != nil {
		return nil, fmt.Errorf("list pending transfers: %w", err)
	}
	for rows.Next() {
		var item PendingRequest
		var expires string
		if err := rows.Scan(&item.Account, &item.Recipient, &item.Amount, &expires); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan pending transfer: %w", err)
		}
		if item.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("parse pending transfer expiry: %w", err)
		}
		if !now.Before(item.ExpiresAt) {
			continue
		}
		item.Type = "transfer"
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("list pending transfers: %w", err)
	}
	_ = rows.Close()
	claimRows, err := database.QueryContext(ctx, `SELECT account, source_reference, amount, expires_at FROM claim_intents
		WHERE user_id = ?`, userID)
	if err != nil {
		return nil, fmt.Errorf("list pending claims: %w", err)
	}
	for claimRows.Next() {
		var item PendingRequest
		var expires int64
		if err := claimRows.Scan(&item.Account, &item.SourceReference, &item.Amount, &expires); err != nil {
			_ = claimRows.Close()
			return nil, fmt.Errorf("scan pending claim: %w", err)
		}
		item.ExpiresAt = time.UnixMilli(expires).UTC()
		if !now.Before(item.ExpiresAt) {
			continue
		}
		item.Type = "claim"
		pending = append(pending, item)
	}
	if err := claimRows.Err(); err != nil {
		_ = claimRows.Close()
		return nil, fmt.Errorf("list pending claims: %w", err)
	}
	if err := claimRows.Close(); err != nil {
		return nil, fmt.Errorf("close pending claims rows: %w", err)
	}
	sortPendingRequests(pending)
	return dedupePendingRequests(pending), nil
}