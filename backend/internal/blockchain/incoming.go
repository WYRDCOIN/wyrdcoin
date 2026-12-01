package blockchain

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// IncomingTransfer is a confirmed send that has not been claimed by its recipient.
type IncomingTransfer struct {
	Reference string `json:"reference"`
	Sender    string `json:"sender,omitempty"`
	Amount    string `json:"amount"`
}

// GetIncoming fetches one page in reference order. The extra entry is used
// by the caller to determine whether another page exists.
func (c *Client) GetIncoming(ctx context.Context, account string, count int, offset uint32) ([]IncomingTransfer, error) {
	var response struct{ Blocks json.RawMessage }
	err := c.call(ctx, map[string]string{
		"action": "receivable", "account": account,
		"count": fmt.Sprint(count), "offset": fmt.Sprint(offset),
		"source": "true", "include_only_confirmed": "true",
	}, &response)
	if err != nil {
		return nil, fmt.Errorf("get incoming transfers: %w", err)
	}
	entries := make([]IncomingTransfer, 0)
	// The bundled node serializes an empty property tree as an empty string.
	blocks := bytes.TrimSpace(response.Blocks)
	if bytes.Equal(blocks, []byte(`""`)) {
		return entries, nil
	}
	var byReference map[string]struct{ Amount, Source string }
	if err := json.Unmarshal(blocks, &byReference); err != nil || byReference == nil || len(byReference) > count {
		return nil, errors.New("invalid incoming transfers response")
	}
	for reference, entry := range byReference {
		decoded, err := hex.DecodeString(reference)
		if err != nil || len(decoded) != 32 || !rawDigits(entry.Amount) {
			return nil, errors.New("invalid incoming transfer")
		}
		entries = append(entries, IncomingTransfer{Reference: reference, Sender: entry.Source, Amount: entry.Amount})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Reference < entries[j].Reference })
	return entries, nil
}
