package blockchain

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// IncomingTransfer is a confirmed send that has not been claimed by its recipient.
type IncomingTransfer struct {
	Reference string `json:"reference"`
	Sender    string `json:"sender,omitempty"`
	Amount    string `json:"amount"`
}

// ErrIncomingUnavailable indicates the source is not confirmed and claimable by this account.
var ErrIncomingUnavailable = errors.New("incoming transfer is no longer available to claim")

// GetClaimableAmount checks a single source without enumerating the incoming list.
func (c *Client) GetClaimableAmount(ctx context.Context, account, reference string) (string, error) {
	var info struct {
		LinkedAccount string `json:"linked_account"`
		Amount        string `json:"amount"`
	}
	err := c.call(ctx, map[string]string{
		"action": "block_info", "hash": reference, "include_linked_account": "true",
	}, &info)
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) && rpcErr.Message == "Block not found" {
		return "", ErrIncomingUnavailable
	}
	if err != nil {
		return "", fmt.Errorf("read incoming source: %w", err)
	}
	canonical := strings.ToLower(account)
	if strings.HasPrefix(canonical, "xrb_") {
		canonical = "nano_" + strings.TrimPrefix(canonical, "xrb_")
	}
	if info.LinkedAccount != canonical {
		return "", ErrIncomingUnavailable
	}
	// This RPC checks that the block is a send, the destination's pending
	// entry still exists, and the send is confirmed.
	var pending struct {
		Exists string `json:"exists"`
	}
	if err := c.call(ctx, map[string]string{
		"action": "receivable_exists", "hash": reference, "include_only_confirmed": "true",
	}, &pending); err != nil {
		return "", fmt.Errorf("check incoming source: %w", err)
	}
	if pending.Exists == "0" {
		return "", ErrIncomingUnavailable
	}
	if pending.Exists != "1" || !rawDigits(info.Amount) || strings.Trim(info.Amount, "0") == "" {
		return "", errors.New("node returned invalid or incomplete incoming source data")
	}
	return info.Amount, nil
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
