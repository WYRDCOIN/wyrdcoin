// Package blockchain contains Nano blockchain integration.
package blockchain

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const defaultWorkTimeout = 30 * time.Second

// WorkTimeout is the maximum time GenerateWork waits for a work result. It can
// be overridden by callers that need to account for slower remote work servers.
var WorkTimeout = defaultWorkTimeout

// GenerateWork asks the configured Nano node to generate work for root. The
// root must be a 32-byte hexadecimal account public key or block hash.
func (c *Client) GenerateWork(ctx context.Context, root string) (string, error) {
	root = strings.TrimSpace(root)
	if err := validateWorkRoot(root); err != nil {
		return "", err
	}
	timeout := WorkTimeout
	if timeout <= 0 {
		return "", fmt.Errorf("Nano work timeout must be positive, got %s", timeout)
	}
	workCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var response struct {
		Work string `json:"work"`
	}
	if err := c.call(workCtx, map[string]string{"action": "work_generate", "hash": root}, &response); err != nil {
		return "", fmt.Errorf("generate Nano work: %w", err)
	}
	if err := ValidateWork(response.Work); err != nil {
		return "", fmt.Errorf("Nano RPC work_generate response: %w", err)
	}
	return strings.ToLower(response.Work), nil
}

// TransferWorkThreshold returns the configured node's default send difficulty
// as a fixed-width hexadecimal string, without losing uint64 precision.
func (c *Client) TransferWorkThreshold(ctx context.Context) (string, error) {
	var response struct {
		Minimum string `json:"network_minimum"`
	}
	if err := c.call(ctx, map[string]string{"action": "active_difficulty"}, &response); err != nil {
		return "", fmt.Errorf("read transfer work threshold: %w", err)
	}
	if len(response.Minimum) != 16 || response.Minimum == "0000000000000000" {
		return "", errors.New("node returned an invalid transfer work threshold")
	}
	if _, err := hex.DecodeString(response.Minimum); err != nil {
		return "", errors.New("node returned an invalid transfer work threshold")
	}
	return strings.ToLower(response.Minimum), nil
}

// ValidateWork asks the configured Nano node to validate a work nonce for
// root. It returns true when the nonce is valid for the root and false when
// the node reports that it is not valid.
func (c *Client) ValidateWork(ctx context.Context, root, work string) (bool, error) {
	root = strings.TrimSpace(root)
	work = strings.TrimSpace(work)
	if err := validateWorkRoot(root); err != nil {
		return false, err
	}
	if err := ValidateWork(work); err != nil {
		return false, err
	}

	var response struct {
		Valid *bool `json:"valid"`
	}
	if err := c.call(ctx, map[string]string{"action": "work_validate", "hash": root, "work": strings.ToLower(work)}, &response); err != nil {
		return false, fmt.Errorf("validate Nano work: %w", err)
	}
	if response.Valid == nil {
		return false, errors.New("Nano RPC work_validate response is missing valid")
	}
	return *response.Valid, nil
}

// ValidateWork checks the format of a Nano work nonce: exactly 8 bytes
// represented as 16 hexadecimal characters.
func ValidateWork(work string) error {
	if len(work) != 16 {
		return fmt.Errorf("Nano work must contain 16 hexadecimal characters, got %d", len(work))
	}
	decoded, err := hex.DecodeString(work)
	if err != nil {
		return fmt.Errorf("Nano work must be hexadecimal: %w", err)
	}
	if len(decoded) != 8 {
		return fmt.Errorf("Nano work must be exactly 8 bytes, got %d", len(decoded))
	}
	return nil
}

func validateWorkRoot(root string) error {
	if len(root) != 64 {
		return fmt.Errorf("Nano work root must contain 64 hexadecimal characters, got %d", len(root))
	}
	if _, err := hex.DecodeString(root); err != nil {
		return fmt.Errorf("Nano work root must be hexadecimal: %w", err)
	}
	return nil
}
