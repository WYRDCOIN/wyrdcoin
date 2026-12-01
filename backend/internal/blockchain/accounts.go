// Package blockchain contains Nano blockchain integration.
package blockchain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const maxRPCResponseSize = 4 << 20

// AccountHistoryEntry contains fields returned for a single Nano account
// history item. Nano node versions may omit some fields, so all are optional.
type AccountHistoryEntry struct {
	Type           string `json:"type"`
	Account        string `json:"account"`
	Amount         string `json:"amount"`
	LocalTimestamp string `json:"local_timestamp"`
	Hash           string `json:"hash"`
	Confirmed      string `json:"confirmed"`
	Work           string `json:"work"`
	Subtype        string `json:"subtype"`
}

// AccountHistory contains history entries and the node's pagination marker.
type AccountHistory struct {
	Entries []AccountHistoryEntry `json:"history"`
	Offset  string                `json:"previous"`
}

// AccountInfo contains the account ledger details returned by account_info.
type AccountInfo struct {
	Frontier                string `json:"frontier"`
	OpenBlock               string `json:"open_block"`
	RepresentativeBlock     string `json:"representative"`
	Representative          string `json:"representative_account"`
	Balance                 string `json:"balance"`
	ModifiedTimestamp       string `json:"modified_timestamp"`
	BlockCount              string `json:"block_count"`
	ConfirmationHeight      string `json:"confirmation_height"`
	ConfirmationHeightFront string `json:"confirmation_height_frontier"`
}

// GetAccountBalance returns the account balance in raw units as a decimal
// string. The account must be a valid Nano account accepted by the node.
func (c *Client) GetAccountBalance(ctx context.Context, account string) (string, error) {
	var response struct {
		Balance string `json:"balance"`
	}
	if err := c.call(ctx, map[string]string{"action": "account_balance", "account": account}, &response); err != nil {
		return "", fmt.Errorf("get Nano account balance: %w", err)
	}
	if response.Balance == "" {
		return "", errors.New("Nano RPC account_balance response is missing balance")
	}
	return response.Balance, nil
}

// AccountFunds is the confirmed balance and confirmed unclaimed amount from
// one node read. Unopened accounts have a zero balance but may have incoming funds.
type AccountFunds struct {
	Balance  string `json:"balance"`
	Incoming string `json:"receivable"`
}

func (c *Client) GetAccountFunds(ctx context.Context, account string) (AccountFunds, error) {
	var funds AccountFunds
	err := c.call(ctx, map[string]string{
		"action": "account_balance", "account": account, "include_only_confirmed": "true",
	}, &funds)
	if err != nil {
		return AccountFunds{}, fmt.Errorf("get account funds: %w", err)
	}
	if !rawDigits(funds.Balance) || !rawDigits(funds.Incoming) {
		return AccountFunds{}, errors.New("account funds response is missing a valid balance or incoming amount")
	}
	return funds, nil
}

func rawDigits(value string) bool {
	return value != "" && len(value) <= 39 && strings.Trim(value, "0123456789") == ""
}

// GetAccountHistory returns account history. Count must be positive; head is an
// optional block hash at which the node starts the page.
func (c *Client) GetAccountHistory(ctx context.Context, account string, count int, head string) (*AccountHistory, error) {
	if count <= 0 {
		return nil, fmt.Errorf("account history count must be positive, got %d", count)
	}
	request := map[string]string{
		"action":  "account_history",
		"account": account,
		"count":   fmt.Sprint(count),
	}
	if head != "" {
		request["head"] = head
	}
	var response AccountHistory
	if err := c.call(ctx, request, &response); err != nil {
		return nil, fmt.Errorf("get Nano account history: %w", err)
	}
	if response.Entries == nil {
		response.Entries = []AccountHistoryEntry{}
	}
	return &response, nil
}

// GetAccountInfo returns account ledger information. If representative is
// true, the node includes the representative account in the response.
func (c *Client) GetAccountInfo(ctx context.Context, account string, representative bool) (*AccountInfo, error) {
	request := map[string]string{"action": "account_info", "account": account}
	if representative {
		request["representative"] = "true"
	}
	var response AccountInfo
	if err := c.call(ctx, request, &response); err != nil {
		return nil, fmt.Errorf("get Nano account info: %w", err)
	}
	if response.Frontier == "" {
		return nil, errors.New("Nano RPC account_info response is missing frontier")
	}
	return &response, nil
}

// CheckAccountExists reports whether the node recognizes account as opened.
// Nano nodes report an unopened account using an RPC error containing
// "account not found"; other RPC or transport failures are returned.
func (c *Client) CheckAccountExists(ctx context.Context, account string) (bool, error) {
	var response struct {
		Frontier string `json:"frontier"`
	}
	if err := c.call(ctx, map[string]string{"action": "account_info", "account": account}, &response); err != nil {
		var rpcErr *RPCError
		if errors.As(err, &rpcErr) && strings.Contains(strings.ToLower(rpcErr.Message), "account not found") {
			return false, nil
		}
		return false, fmt.Errorf("check Nano account existence: %w", err)
	}
	return response.Frontier != "", nil
}

// IsUnopenedAccount reports the node's specific missing-account response.
// Transport errors and other RPC messages must not be treated as zero balance.
func IsUnopenedAccount(err error) bool {
	var rpcErr *RPCError
	return errors.As(err, &rpcErr) && strings.EqualFold(strings.TrimSpace(rpcErr.Message), "account not found")
}

// RPCError is an error returned by the Nano node in an HTTP 200 response.
type RPCError struct {
	Message string
}

func (e *RPCError) Error() string { return "Nano RPC error: " + e.Message }

type rpcErrorResponse struct {
	Error string `json:"error"`
}

func (c *Client) call(ctx context.Context, request any, response any) error {
	if c == nil {
		return errors.New("Nano RPC client is nil")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("encode Nano RPC request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create Nano RPC request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send Nano RPC request: %w", err)
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, maxRPCResponseSize+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("read Nano RPC response: %w", err)
	}
	if len(data) > maxRPCResponseSize {
		return fmt.Errorf("Nano RPC response exceeds %d bytes", maxRPCResponseSize)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Nano RPC returned HTTP status %s", resp.Status)
	}
	var rpcErr rpcErrorResponse
	if err := json.Unmarshal(data, &rpcErr); err != nil {
		return fmt.Errorf("decode Nano RPC response: %w", err)
	}
	if rpcErr.Error != "" {
		return &RPCError{Message: rpcErr.Error}
	}
	if err := json.Unmarshal(data, response); err != nil {
		return fmt.Errorf("decode Nano RPC response: %w", err)
	}
	return nil
}
