// Package blockchain contains Nano blockchain integration.
package blockchain

import (
	"context"
	"errors"
	"fmt"
)

// Block contains the JSON block payload returned by Nano RPC. Nano block
// fields vary by subtype, but these are the fields used by state blocks.
type Block struct {
	Type           string `json:"type,omitempty"`
	Account        string `json:"account,omitempty"`
	Previous       string `json:"previous,omitempty"`
	Representative string `json:"representative,omitempty"`
	Balance        string `json:"balance,omitempty"`
	Link           string `json:"link,omitempty"`
	LinkAsAccount  string `json:"link_as_account,omitempty"`
	Signature      string `json:"signature,omitempty"`
	Work           string `json:"work,omitempty"`
	Subtype        string `json:"subtype,omitempty"`
}

// TransactionStatus describes whether a block is known and confirmed by the
// node. Confirmed is nil when the node does not provide confirmation status.
type TransactionStatus struct {
	Hash      string `json:"hash"`
	Confirmed *bool  `json:"confirmed,omitempty"`
}

// SendTransaction submits a signed Nano block and returns its hash. Work must
// be provided by the caller; work generation is exposed separately by the
// blockchain work API.
func (c *Client) SendTransaction(ctx context.Context, block Block) (string, error) {
	if block.Account == "" {
		return "", errors.New("Nano block account is required")
	}
	if block.Signature == "" {
		return "", errors.New("Nano block signature is required")
	}
	if block.Work == "" {
		return "", errors.New("Nano block work is required")
	}

	// The node's state-block decoder requires link, even when the public
	// transfer template supplies the destination as link_as_account.
	if block.Type == "state" && block.Link == "" {
		block.Link = block.LinkAsAccount
	}
	var response struct {
		Hash string `json:"hash"`
	}
	if err := c.call(ctx, map[string]any{"action": "process", "json_block": "true", "block": block}, &response); err != nil {
		return "", fmt.Errorf("send Nano transaction: %w", err)
	}
	if response.Hash == "" {
		return "", errors.New("Nano RPC process response is missing hash")
	}
	return response.Hash, nil
}

// GetTransactionStatus returns whether the node knows the block and, when
// available, whether it has been confirmed.
func (c *Client) GetTransactionStatus(ctx context.Context, hash string) (*TransactionStatus, error) {
	if hash == "" {
		return nil, errors.New("Nano block hash is required")
	}
	var response struct {
		Confirmed *bool `json:"confirmed"`
	}
	if err := c.call(ctx, map[string]string{"action": "block_confirmed", "hash": hash}, &response); err != nil {
		var rpcErr *RPCError
		if errors.As(err, &rpcErr) && rpcErr.Message == "Block not found" {
			return &TransactionStatus{Hash: hash}, nil
		}
		return nil, fmt.Errorf("get Nano transaction status: %w", err)
	}
	return &TransactionStatus{Hash: hash, Confirmed: response.Confirmed}, nil
}

// GetBlock retrieves the block with hash. The node response may omit the block
// for a pruned or unavailable hash, in which case an error is returned.
func (c *Client) GetBlock(ctx context.Context, hash string) (*Block, error) {
	if hash == "" {
		return nil, errors.New("Nano block hash is required")
	}
	var response struct {
		Contents *Block `json:"contents"`
	}
	if err := c.call(ctx, map[string]string{"action": "block_info", "json_block": "true", "hash": hash}, &response); err != nil {
		return nil, fmt.Errorf("get Nano block: %w", err)
	}
	if response.Contents == nil {
		return nil, errors.New("Nano RPC block_info response is missing contents")
	}
	return response.Contents, nil
}

// VerifyBlock reports whether the node recognizes the block hash and its
// contents can be retrieved. Unknown or pruned blocks return false; transport
// and other RPC errors are returned.
func (c *Client) VerifyBlock(ctx context.Context, hash string) (bool, error) {
	if hash == "" {
		return false, errors.New("Nano block hash is required")
	}
	_, err := c.GetBlock(ctx, hash)
	if err == nil {
		return true, nil
	}
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) && rpcErr.Message == "Block not found" {
		return false, nil
	}
	return false, err
}
