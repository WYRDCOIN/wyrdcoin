package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/wyrdcoin/backend/internal/blockchain"
)

const defaultTransferIntentTTL = 5 * time.Minute

// ErrTransferIntentUnavailable indicates a missing, expired, consumed, or
// user-mismatched transfer intent.
var ErrTransferIntentUnavailable = errors.New("transfer intent is invalid, expired, or already used")

// ErrSenderUnopened means the sending account has not received funds on this network.
var ErrSenderUnopened = errors.New("the sending account has not received funds on this network")

// TransferTemplate is the unsigned state block data needed by a client to do
// work and sign a transfer locally.
type TransferTemplate struct {
	TransferID    string           `json:"transfer_id"`
	ExpiresAt     time.Time        `json:"expires_at"`
	WorkRoot      string           `json:"work_root"`
	WorkThreshold string           `json:"work_threshold"`
	Block         blockchain.Block `json:"block"`
}

// PrepareTransfer validates transfer intent and stores a short-lived template.
func (s *TransferService) PrepareTransfer(ctx context.Context, userID int64, account string, request TransferRequest) (*TransferTemplate, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	account = strings.TrimSpace(account)
	request.Recipient = strings.TrimSpace(request.Recipient)
	request.Amount = strings.TrimSpace(request.Amount)
	if err := validateTransferIntent(request); err != nil {
		return nil, err
	}
	user, err := s.getTransferUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(account, user.NanoAccount) {
		return nil, fmt.Errorf("account does not belong to authenticated user")
	}
	info, err := s.blockchain.GetAccountInfo(ctx, user.NanoAccount, true)
	if blockchain.IsUnopenedAccount(err) {
		return nil, ErrSenderUnopened
	}
	if err != nil {
		return nil, fmt.Errorf("get transfer account info: %w", err)
	}
	if info == nil || strings.TrimSpace(info.Frontier) == "" {
		return nil, fmt.Errorf("Nano node returned empty account frontier")
	}
	frontier := strings.TrimSpace(info.Frontier)
	balanceRaw, err := s.blockchain.GetAccountBalance(ctx, user.NanoAccount)
	if err != nil {
		return nil, fmt.Errorf("get transfer balance: %w", err)
	}
	balanceValue, ok := new(big.Int).SetString(strings.TrimSpace(balanceRaw), 10)
	if !ok || balanceValue.Sign() < 0 {
		return nil, fmt.Errorf("Nano node returned an invalid account balance")
	}
	amount, _ := new(big.Int).SetString(request.Amount, 10)
	if balanceValue.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient balance")
	}
	workThreshold, err := s.blockchain.TransferWorkThreshold(ctx)
	if err != nil {
		return nil, fmt.Errorf("prepare transfer work: %w", err)
	}
	nextBalance := new(big.Int).Sub(balanceValue, amount).String()
	transferID, transferHash, err := newTransferID()
	if err != nil {
		return nil, fmt.Errorf("generate transfer ID: %w", err)
	}
	expiresAt := time.Now().UTC().Add(defaultTransferIntentTTL)
	block := blockchain.Block{
		Type: "state", Account: user.NanoAccount, Previous: frontier,
		Representative: strings.TrimSpace(info.RepresentativeBlock), Balance: nextBalance,
		LinkAsAccount: request.Recipient, Subtype: "send",
	}
	if err := s.transferIntents().insert(ctx, transferHash, userID, user.NanoAccount, request, block, expiresAt); err != nil {
		return nil, fmt.Errorf("store transfer intent: %w", err)
	}
	s.notifyLive(userID)
	return &TransferTemplate{TransferID: transferID, ExpiresAt: expiresAt, WorkRoot: frontier, WorkThreshold: workThreshold, Block: block}, nil
}

// SubmitPreparedTransfer applies client work and signature to a stored template,
// verifies the template is still current, then submits it once.
func (s *TransferService) SubmitPreparedTransfer(ctx context.Context, userID int64, account string, transferID string, signature string, work string) (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	transferID = strings.TrimSpace(transferID)
	signature = strings.TrimSpace(signature)
	account = strings.TrimSpace(account)
	work = strings.TrimSpace(work)
	if userID <= 0 || account == "" || transferID == "" || signature == "" || work == "" {
		return "", fmt.Errorf("user ID, account, transfer ID, signature, and work are required")
	}
	transferHash := hashTransferID(transferID)
	intent, err := s.transferIntents().get(ctx, transferHash, userID)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(account, intent.account) {
		return "", ErrTransferIntentUnavailable
	}
	if !time.Now().UTC().Before(intent.expiresAt) {
		_ = s.transferIntents().delete(ctx, transferHash, userID)
		return "", ErrTransferIntentUnavailable
	}
	info, err := s.blockchain.GetAccountInfo(ctx, intent.account, true)
	if err != nil {
		return "", fmt.Errorf("check transfer account frontier: %w", err)
	}
	if info == nil || !strings.EqualFold(strings.TrimSpace(info.Frontier), intent.block.Previous) {
		return "", fmt.Errorf("transfer intent is stale; account frontier changed")
	}
	currentBalance, ok := new(big.Int).SetString(strings.TrimSpace(info.Balance), 10)
	if !ok || currentBalance.Sign() < 0 {
		return "", fmt.Errorf("Nano node returned an invalid account balance")
	}
	amount, ok := new(big.Int).SetString(intent.request.Amount, 10)
	if !ok || new(big.Int).Sub(currentBalance, amount).String() != intent.block.Balance {
		return "", fmt.Errorf("transfer intent is stale; account balance changed")
	}
	block := intent.block
	block.Signature = signature
	block.Work = work
	if err := s.transferIntents().consume(ctx, transferHash, userID); err != nil {
		return "", err
	}
	hash, err := s.blockchain.SendTransaction(ctx, block)
	if err != nil {
		return "", fmt.Errorf("send transfer: %w", err)
	}
	if err := s.RecordTransaction(ctx, userID, hash); err != nil {
		return hash, err
	}
	s.notifyLive(userID)
	return hash, nil
}

func validateTransferIntent(request TransferRequest) error {
	if err := blockchain.ValidateAccountAddress(request.Recipient); err != nil {
		return fmt.Errorf("invalid recipient: %w", err)
	}
	amount, ok := new(big.Int).SetString(strings.TrimSpace(request.Amount), 10)
	if !ok || amount.Sign() <= 0 {
		return fmt.Errorf("amount must be a positive integer in raw Nano units")
	}
	return nil
}

func newTransferID() (string, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	return id, hashTransferID(id), nil
}

func hashTransferID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type storedTransferIntent struct {
	account   string
	request   TransferRequest
	block     blockchain.Block
	expiresAt time.Time
}

func marshalTransferBlock(block blockchain.Block) string {
	data, _ := json.Marshal(block)
	return string(data)
}

func jsonUnmarshalTransferBlock(raw string, block *blockchain.Block) error {
	return json.Unmarshal([]byte(raw), block)
}

type transferIntentStore struct {
	db *sql.DB
}

func (s *TransferService) transferIntents() *transferIntentStore {
	return &transferIntentStore{db: s.usersDatabase()}
}

func (s *TransferService) usersDatabase() *sql.DB {
	provider, ok := s.users.(interface{ DB() *sql.DB })
	if !ok {
		return nil
	}
	return provider.DB()
}

func (s *transferIntentStore) insert(ctx context.Context, hash string, userID int64, account string, request TransferRequest, block blockchain.Block, expiresAt time.Time) error {
	if s.db == nil {
		return fmt.Errorf("transfer intent storage is unavailable")
	}
	data, err := json.Marshal(block)
	if err != nil {
		return fmt.Errorf("encode transfer block: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO transfer_intents (token_hash, user_id, account, recipient, amount, block_json, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, hash, userID, account, request.Recipient, request.Amount, string(data), expiresAt.Format(time.RFC3339Nano))
	return err
}

func (s *transferIntentStore) get(ctx context.Context, hash string, userID int64) (storedTransferIntent, error) {
	if s.db == nil {
		return storedTransferIntent{}, fmt.Errorf("transfer intent storage is unavailable")
	}
	var result storedTransferIntent
	var rawBlock, rawExpiry string
	err := s.db.QueryRowContext(ctx, `SELECT account, recipient, amount, block_json, expires_at FROM transfer_intents WHERE token_hash = ? AND user_id = ? AND consumed_at IS NULL`, hash, userID).Scan(&result.account, &result.request.Recipient, &result.request.Amount, &rawBlock, &rawExpiry)
	if errors.Is(err, sql.ErrNoRows) {
		return storedTransferIntent{}, ErrTransferIntentUnavailable
	}
	if err != nil {
		return storedTransferIntent{}, fmt.Errorf("load transfer intent: %w", err)
	}
	if err := jsonUnmarshalTransferBlock(rawBlock, &result.block); err != nil {
		return storedTransferIntent{}, fmt.Errorf("decode transfer intent: %w", err)
	}
	result.expiresAt, err = time.Parse(time.RFC3339Nano, rawExpiry)
	if err != nil {
		return storedTransferIntent{}, fmt.Errorf("parse transfer expiry: %w", err)
	}
	return result, nil
}

func (s *transferIntentStore) consume(ctx context.Context, hash string, userID int64) error {
	if s.db == nil {
		return fmt.Errorf("transfer intent storage is unavailable")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE transfer_intents SET consumed_at = CURRENT_TIMESTAMP WHERE token_hash = ? AND user_id = ? AND consumed_at IS NULL AND expires_at > CURRENT_TIMESTAMP`, hash, userID)
	if err != nil {
		return fmt.Errorf("consume transfer intent: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check consumed transfer intent: %w", err)
	}
	if rows != 1 {
		return ErrTransferIntentUnavailable
	}
	return nil
}

func (s *transferIntentStore) delete(ctx context.Context, hash string, userID int64) error {
	if s.db == nil {
		return fmt.Errorf("transfer intent storage is unavailable")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM transfer_intents WHERE token_hash = ? AND user_id = ?`, hash, userID)
	return err
}
