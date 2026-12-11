package services

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wyrdcoin/backend/internal/blockchain"
)

const defaultRepresentativeChangeIntentTTL = 5 * time.Minute

var (
	ErrRepresentativeChangeIntentUnavailable = errors.New("representative change intent is invalid, expired, already used, or stale")
	ErrRepresentativeChangeAccountUnopened   = errors.New("representative change account is not open")
	ErrRepresentativeChangeAccountNotOwned   = errors.New("account does not belong to authenticated user")
	ErrRepresentativeUnchanged               = errors.New("account already uses that representative")
	ErrRepresentativeChangeRejected          = errors.New("representative change signature or work was rejected")
	ErrInvalidRepresentativeChangeSubmission = errors.New("invalid representative change ID, signature, or work")
)

// RepresentativeStatus describes the current representative and the configured
// default, if the network has one.
type RepresentativeStatus struct {
	CurrentRepresentative string `json:"current_representative,omitempty"`
	DefaultRepresentative string `json:"default_representative,omitempty"`
	Open                  bool   `json:"open"`
	IsDefault             bool   `json:"is_default"`
}

// GetRepresentativeStatus reports the signed-in user's current representative
// and configured default without changing ledger state.
func (s *TransferService) GetRepresentativeStatus(ctx context.Context, userID int64, account string) (*RepresentativeStatus, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	user, err := s.getTransferUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(strings.TrimSpace(account), user.NanoAccount) {
		return nil, ErrRepresentativeChangeAccountNotOwned
	}
	status := &RepresentativeStatus{DefaultRepresentative: s.defaultRepresentative}
	info, err := s.blockchain.GetAccountInfo(ctx, user.NanoAccount, true)
	if blockchain.IsUnopenedAccount(err) {
		return status, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get representative status: %w", err)
	}
	if info == nil {
		return nil, errors.New("Nano node returned no representative status")
	}
	current := strings.TrimSpace(info.RepresentativeBlock)
	if err := blockchain.ValidateAccountAddress(current); err != nil {
		return nil, fmt.Errorf("Nano node returned an invalid account representative: %w", err)
	}
	status.CurrentRepresentative = current
	status.Open = true
	status.IsDefault = status.DefaultRepresentative != "" && strings.EqualFold(current, status.DefaultRepresentative)
	return status, nil
}

// RepresentativeChangeTemplate is the unsigned state block for changing one
// account's representative. The client performs work and signs locally.
type RepresentativeChangeTemplate struct {
	ChangeID               string           `json:"change_id"`
	ExpiresAt              time.Time        `json:"expires_at"`
	PreviousRepresentative string           `json:"previous_representative"`
	Representative         string           `json:"representative"`
	WorkRoot               string           `json:"work_root"`
	WorkThreshold          string           `json:"work_threshold"`
	Block                  blockchain.Block `json:"block"`
}

// PrepareRepresentativeChange builds a short-lived, account-scoped template.
// It does not publish a block or handle private keys.
func (s *TransferService) PrepareRepresentativeChange(ctx context.Context, userID int64, account, representative string) (*RepresentativeChangeTemplate, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	account = strings.TrimSpace(account)
	representative = strings.TrimSpace(representative)
	if err := blockchain.ValidateAccountAddress(representative); err != nil {
		return nil, fmt.Errorf("invalid representative: %w", err)
	}
	user, err := s.getTransferUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(account, user.NanoAccount) {
		return nil, ErrRepresentativeChangeAccountNotOwned
	}

	info, err := s.blockchain.GetAccountInfo(ctx, user.NanoAccount, true)
	if blockchain.IsUnopenedAccount(err) {
		return nil, ErrRepresentativeChangeAccountUnopened
	}
	if err != nil {
		return nil, fmt.Errorf("get representative change account info: %w", err)
	}
	if info == nil {
		return nil, errors.New("Nano node returned no representative change account info")
	}
	frontier := strings.ToUpper(strings.TrimSpace(info.Frontier))
	if !claimHash(frontier) || frontier == zeroPrevious {
		return nil, errors.New("Nano node returned an invalid account frontier")
	}
	previousRepresentative := strings.TrimSpace(info.RepresentativeBlock)
	if err := blockchain.ValidateAccountAddress(previousRepresentative); err != nil {
		return nil, fmt.Errorf("Nano node returned an invalid account representative: %w", err)
	}
	if strings.EqualFold(previousRepresentative, representative) {
		return nil, ErrRepresentativeUnchanged
	}
	balance, ok := claimAmount(strings.TrimSpace(info.Balance))
	if !ok {
		return nil, errors.New("Nano node returned an invalid account balance")
	}
	workThreshold, err := s.blockchain.TransferWorkThreshold(ctx)
	if err != nil {
		return nil, fmt.Errorf("prepare representative change work: %w", err)
	}
	changeID, tokenHash, err := newTransferID()
	if err != nil {
		return nil, fmt.Errorf("generate representative change ID: %w", err)
	}
	expiresAt := time.Now().UTC().Add(defaultRepresentativeChangeIntentTTL)
	block := blockchain.Block{
		Type: "state", Subtype: "change", Account: user.NanoAccount, Previous: frontier,
		Representative: representative, Balance: balance.String(), Link: zeroPrevious,
	}
	if err := s.representativeChangeIntents().insert(ctx, tokenHash, userID, strings.ToLower(user.NanoAccount), previousRepresentative, representative, block, expiresAt); err != nil {
		return nil, fmt.Errorf("store representative change intent: %w", err)
	}
	return &RepresentativeChangeTemplate{
		ChangeID: changeID, ExpiresAt: expiresAt, PreviousRepresentative: previousRepresentative,
		Representative: representative, WorkRoot: frontier, WorkThreshold: workThreshold, Block: block,
	}, nil
}

// SubmitRepresentativeChange consumes the prepared intent once, confirms that
// its ledger snapshot is still current, then submits only the client's
// signature and work to the node.
func (s *TransferService) SubmitRepresentativeChange(ctx context.Context, userID int64, account, changeID, signature, work string) (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	account = strings.ToLower(strings.TrimSpace(account))
	changeID = strings.TrimSpace(changeID)
	signature = strings.TrimSpace(signature)
	work = strings.TrimSpace(work)
	if userID <= 0 || account == "" || !validOpaqueID(changeID) || !validHexBytes(signature, 64) || !validHexBytes(work, 8) {
		return "", ErrInvalidRepresentativeChangeSubmission
	}

	intent, err := s.representativeChangeIntents().consume(ctx, hashTransferID(changeID), userID, account, time.Now().UTC().UnixMilli())
	if err != nil {
		return "", err
	}
	info, err := s.blockchain.GetAccountInfo(ctx, intent.account, true)
	if err != nil {
		if blockchain.IsUnopenedAccount(err) {
			return "", ErrRepresentativeChangeIntentUnavailable
		}
		return "", fmt.Errorf("check representative change account state: %w", err)
	}
	if info == nil || !strings.EqualFold(strings.TrimSpace(info.Frontier), intent.block.Previous) ||
		!strings.EqualFold(strings.TrimSpace(info.RepresentativeBlock), intent.previousRepresentative) {
		return "", ErrRepresentativeChangeIntentUnavailable
	}
	balance, ok := claimAmount(strings.TrimSpace(info.Balance))
	if !ok || balance.String() != intent.block.Balance {
		return "", ErrRepresentativeChangeIntentUnavailable
	}

	block := intent.block
	block.Signature, block.Work = signature, work
	hash, err := s.blockchain.SendTransaction(ctx, block)
	if err != nil {
		var rpcErr *blockchain.RPCError
		if errors.As(err, &rpcErr) {
			switch rpcErr.Message {
			case "Bad signature", "Block work is insufficient":
				return "", ErrRepresentativeChangeRejected
			case "Fork", "Old block", "Gap previous block":
				return "", ErrRepresentativeChangeIntentUnavailable
			}
		}
		return "", fmt.Errorf("publish representative change: %w", err)
	}
	s.notifyLive(userID)
	return hash, nil
}

func validOpaqueID(id string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(id)
	return err == nil && len(decoded) == 32
}

func validHexBytes(value string, length int) bool {
	if len(value) != length*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == length
}

type storedRepresentativeChangeIntent struct {
	account                string
	previousRepresentative string
	representative         string
	block                  blockchain.Block
}

type representativeChangeIntentStore struct {
	db *sql.DB
}

func (s *TransferService) representativeChangeIntents() *representativeChangeIntentStore {
	return &representativeChangeIntentStore{db: s.usersDatabase()}
}

func (s *representativeChangeIntentStore) insert(ctx context.Context, tokenHash string, userID int64, account, previousRepresentative, representative string, block blockchain.Block, expiresAt time.Time) error {
	if s.db == nil {
		return errors.New("representative change intent storage is unavailable")
	}
	data, err := json.Marshal(block)
	if err != nil {
		return fmt.Errorf("encode representative change block: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO representative_change_intents
		(token_hash, user_id, account, previous_representative, representative, block_json, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, tokenHash, userID, account, previousRepresentative, representative, string(data), expiresAt.UnixMilli())
	return err
}

func (s *representativeChangeIntentStore) consume(ctx context.Context, tokenHash string, userID int64, account string, now int64) (storedRepresentativeChangeIntent, error) {
	if s.db == nil {
		return storedRepresentativeChangeIntent{}, errors.New("representative change intent storage is unavailable")
	}
	var result storedRepresentativeChangeIntent
	var rawBlock string
	err := s.db.QueryRowContext(ctx, `DELETE FROM representative_change_intents
		WHERE token_hash = ? AND user_id = ? AND account = ? AND expires_at > ?
		RETURNING account, previous_representative, representative, block_json`, tokenHash, userID, account, now).
		Scan(&result.account, &result.previousRepresentative, &result.representative, &rawBlock)
	if errors.Is(err, sql.ErrNoRows) {
		return storedRepresentativeChangeIntent{}, ErrRepresentativeChangeIntentUnavailable
	}
	if err != nil {
		return storedRepresentativeChangeIntent{}, fmt.Errorf("consume representative change intent: %w", err)
	}
	if err := json.Unmarshal([]byte(rawBlock), &result.block); err != nil {
		return storedRepresentativeChangeIntent{}, fmt.Errorf("decode representative change intent: %w", err)
	}
	if !strings.EqualFold(result.block.Representative, result.representative) {
		return storedRepresentativeChangeIntent{}, errors.New("representative change intent block does not match its target")
	}
	return result, nil
}
