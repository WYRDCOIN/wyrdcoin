package services

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/wyrdcoin/backend/internal/blockchain"
)

const zeroPrevious = "0000000000000000000000000000000000000000000000000000000000000000"

var (
	ErrInvalidClaimSource     = errors.New("invalid incoming source reference")
	ErrClaimAccountNotOwned   = errors.New("account does not belong to authenticated user")
	ErrClaimIntentUnavailable = errors.New("claim intent is invalid, expired, already used, or stale")
	ErrInvalidClaimSubmission = errors.New("invalid claim ID, signature, or work")
	ErrClaimRejected          = errors.New("claim signature or work was rejected")
)

// ClaimTemplate contains the unsigned block and the ledger snapshot used to
// build it. The client checks this snapshot against the reviewed balance.
type ClaimTemplate struct {
	ClaimID        string           `json:"claim_id"`
	ExpiresAt      time.Time        `json:"expires_at"`
	Amount         string           `json:"amount"`
	Previous       string           `json:"previous"`
	Representative string           `json:"representative"`
	WorkRoot       string           `json:"work_root"`
	WorkThreshold  string           `json:"work_threshold"`
	Block          blockchain.Block `json:"block"`
}

func (s *TransferService) PrepareClaim(ctx context.Context, userID int64, account, reference string) (*ClaimTemplate, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if !claimHash(reference) || reference == zeroPrevious {
		return nil, ErrInvalidClaimSource
	}
	reference = strings.ToUpper(reference)
	user, err := s.users.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get claim user: %w", err)
	}
	if account == "" || account != strings.TrimSpace(user.NanoAccount) {
		return nil, ErrClaimAccountNotOwned
	}
	key, err := blockchain.AccountPublicKey(account)
	if err != nil {
		return nil, err
	}
	ledger, ok := s.blockchain.(interface {
		GetClaimableAmount(context.Context, string, string) (string, error)
	})
	if !ok {
		return nil, errors.New("claim preparation is unavailable")
	}
	amount, err := ledger.GetClaimableAmount(ctx, account, reference)
	if err != nil {
		return nil, err
	}

	// Opening claims use the configured network representative when present;
	// otherwise preserve the existing self-representative default.
	previous, representative, root, balance := zeroPrevious, account, strings.ToUpper(hex.EncodeToString(key)), "0"
	if s.defaultRepresentative != "" {
		representative = s.defaultRepresentative
	}
	info, err := s.blockchain.GetAccountInfo(ctx, account, true)
	switch {
	case blockchain.IsUnopenedAccount(err):
	case err != nil:
		return nil, fmt.Errorf("read claim account state: %w", err)
	default:
		if info == nil || !claimHash(info.Frontier) || info.Frontier == zeroPrevious || blockchain.ValidateAccountAddress(info.RepresentativeBlock) != nil {
			return nil, errors.New("invalid claim account state")
		}
		previous, representative, balance = info.Frontier, info.RepresentativeBlock, info.Balance
		root = previous
	}
	current, validBalance := claimAmount(balance)
	incoming, validAmount := claimAmount(amount)
	if !validBalance || !validAmount || incoming.Sign() <= 0 {
		return nil, errors.New("invalid claim balance or amount")
	}
	next := new(big.Int).Add(current, incoming)
	if next.BitLen() > 128 {
		return nil, errors.New("claim balance exceeds ledger limit")
	}

	// The bundled node's network_minimum is its base threshold (the maximum
	// across all ledger versions and subtypes), not its receive minimum.
	threshold, err := s.blockchain.TransferWorkThreshold(ctx)
	if err != nil {
		return nil, err
	}
	id, hash, err := newTransferID()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	expiry := now.Add(defaultTransferIntentTTL).Truncate(time.Millisecond)
	block := blockchain.Block{Type: "state", Subtype: "receive", Account: account, Previous: previous,
		Representative: representative, Balance: next.String(), Link: reference}
	database := s.usersDatabase()
	if database == nil {
		return nil, errors.New("claim intent storage is unavailable")
	}
	if _, err := database.ExecContext(ctx, `DELETE FROM claim_intents WHERE expires_at <= ?`, now.UnixMilli()); err != nil {
		return nil, fmt.Errorf("prune claim intents: %w", err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO claim_intents (token_hash, user_id, account, source_reference, amount, block_json, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		hash, userID, account, reference, incoming.String(), marshalTransferBlock(block), expiry.UnixMilli()); err != nil {
		return nil, fmt.Errorf("store claim intent: %w", err)
	}
	s.notifyLive(userID)
	return &ClaimTemplate{ClaimID: id, ExpiresAt: expiry, Amount: incoming.String(), Previous: previous,
		Representative: representative, WorkRoot: root, WorkThreshold: threshold, Block: block}, nil
}

// SubmitPreparedClaim consumes the scoped intent before attempting publication.
// The node still makes the final atomic ledger checks and verifies the signature.
func (s *TransferService) SubmitPreparedClaim(ctx context.Context, userID int64, account, id, signature, work string) (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	token, idErr := base64.RawURLEncoding.Strict().DecodeString(id)
	sig, sigErr := hex.DecodeString(signature)
	nonce, workErr := hex.DecodeString(work)
	if idErr != nil || len(token) != 32 || sigErr != nil || len(sig) != 64 || workErr != nil || len(nonce) != 8 {
		return "", ErrInvalidClaimSubmission
	}
	user, err := s.users.GetUserByID(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("get claim user: %w", err)
	}
	if account == "" || account != strings.TrimSpace(user.NanoAccount) {
		return "", ErrClaimAccountNotOwned
	}
	database := s.usersDatabase()
	ledger, ok := s.blockchain.(interface {
		GetClaimableAmount(context.Context, string, string) (string, error)
	})
	if database == nil || !ok {
		return "", errors.New("claim submission is unavailable")
	}
	var source, amount, rawBlock string
	var expiry int64
	err = database.QueryRowContext(ctx, `DELETE FROM claim_intents
		WHERE token_hash = ? AND user_id = ? AND account = ? AND expires_at > ?
		RETURNING source_reference, amount, block_json, expires_at`,
		hashTransferID(id), userID, account, time.Now().UnixMilli()).Scan(&source, &amount, &rawBlock, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrClaimIntentUnavailable
	}
	if err != nil {
		return "", fmt.Errorf("consume claim intent: %w", err)
	}
	var block blockchain.Block
	if err := jsonUnmarshalTransferBlock(rawBlock, &block); err != nil {
		return "", fmt.Errorf("decode claim intent: %w", err)
	}
	info, err := s.blockchain.GetAccountInfo(ctx, account, true)
	balance := "0"
	switch {
	case blockchain.IsUnopenedAccount(err):
		if block.Previous != zeroPrevious {
			return "", ErrClaimIntentUnavailable
		}
	case err != nil:
		return "", fmt.Errorf("check claim account state: %w", err)
	default:
		if info == nil {
			return "", errors.New("missing claim account state")
		}
		if block.Previous == zeroPrevious || !strings.EqualFold(info.Frontier, block.Previous) || info.RepresentativeBlock != block.Representative {
			return "", ErrClaimIntentUnavailable
		}
		balance = info.Balance
	}
	claimable, err := ledger.GetClaimableAmount(ctx, account, source)
	if err != nil {
		return "", err
	}
	incoming, validAmount := claimAmount(claimable)
	current, validBalance := claimAmount(balance)
	if !validAmount || !validBalance {
		return "", errors.New("invalid claim balance or amount")
	}
	if incoming.String() != amount || new(big.Int).Add(current, incoming).String() != block.Balance || time.Now().UnixMilli() >= expiry {
		return "", ErrClaimIntentUnavailable
	}
	block.Signature, block.Work = signature, work
	hash, err := s.blockchain.SendTransaction(ctx, block)
	if err != nil {
		var rpcErr *blockchain.RPCError
		if errors.As(err, &rpcErr) {
			switch rpcErr.Message {
			case "Bad signature", "Block work is insufficient":
				return "", ErrClaimRejected
			case "Fork", "Unreceivable", "Gap previous block", "Gap source block", "Old block":
				return "", ErrClaimIntentUnavailable
			}
		}
		return "", fmt.Errorf("publish claim: %w", err)
	}
	s.notifyLive(userID)
	// Wallet history is read from the ledger, including unconfirmed entries.
	return hash, nil
}

func claimHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func claimAmount(s string) (*big.Int, bool) {
	if len(s) == 0 || len(s) > 39 || strings.Trim(s, "0123456789") != "" {
		return nil, false
	}
	n, ok := new(big.Int).SetString(s, 10)
	return n, ok && n.BitLen() <= 128
}
