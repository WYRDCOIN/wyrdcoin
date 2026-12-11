// Package services contains business logic.
package services

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/db/repositories"
	"github.com/wyrdcoin/backend/internal/models"
)

// TransferUserStore provides the user lookup required by TransferService.
type TransferUserStore interface {
	GetUserByID(ctx context.Context, id int64) (models.User, error)
}

// TransferStore persists app-initiated transfer hashes.
type TransferStore interface {
	CreateTransaction(ctx context.Context, transaction *models.Transaction) error
}

// NanoTransferClient provides the Nano operations needed to send and verify a
// transfer. SendTransaction submits a signed block; the service does not hold
// or use private keys.
type NanoTransferClient interface {
	GetAccountBalance(ctx context.Context, account string) (string, error)
	GetAccountInfo(ctx context.Context, account string, representative bool) (*blockchain.AccountInfo, error)
	GenerateWork(ctx context.Context, root string) (string, error)
	TransferWorkThreshold(ctx context.Context) (string, error)
	SendTransaction(ctx context.Context, block blockchain.Block) (string, error)
	VerifyBlock(ctx context.Context, hash string) (bool, error)
}

// TransferRequest contains the intended recipient and amount in raw Nano units.
type TransferRequest struct {
	Recipient string
	Amount    string
}

// LiveNotifier receives a notification whenever a user's live wallet state
// may have changed, such as after preparing or submitting a transfer or
// claim. Implementations must not block the calling request.
type LiveNotifier interface {
	Notify(userID int64)
}

// TransferService validates and submits signed Nano transfers for a user.
type TransferService struct {
	users                 TransferUserStore
	transactions          TransferStore
	blockchain            NanoTransferClient
	liveNotifier          LiveNotifier
	defaultRepresentative string
}

// SetLiveNotifier attaches an optional live-update notifier. Passing nil
// disables notifications.
func (s *TransferService) SetLiveNotifier(notifier LiveNotifier) {
	s.liveNotifier = notifier
}

// SetDefaultRepresentative selects the representative used when a claim opens
// a new account. Existing accounts always keep their on-ledger representative.
func (s *TransferService) SetDefaultRepresentative(account string) error {
	account = strings.TrimSpace(account)
	if account != "" {
		if err := blockchain.ValidateAccountAddress(account); err != nil {
			return fmt.Errorf("invalid default representative: %w", err)
		}
	}
	s.defaultRepresentative = account
	return nil
}

// notifyLive asks the live notifier to refresh the user's live state, if one
// is attached. Notification failures must not fail wallet operations.
func (s *TransferService) notifyLive(userID int64) {
	if s.liveNotifier != nil {
		s.liveNotifier.Notify(userID)
	}
}

// NewTransferService constructs a transfer service backed by user and
// transaction repositories and a Nano RPC client.
func NewTransferService(users TransferUserStore, transactions TransferStore, nano NanoTransferClient) (*TransferService, error) {
	if users == nil {
		return nil, fmt.Errorf("user repository is required")
	}
	if transactions == nil {
		return nil, fmt.Errorf("transaction repository is required")
	}
	if nano == nil {
		return nil, fmt.Errorf("Nano transfer client is required")
	}
	return &TransferService{users: users, transactions: transactions, blockchain: nano}, nil
}

// ValidateTransfer validates the recipient format and amount, then checks
// that the sender has sufficient on-chain balance.
func (s *TransferService) ValidateTransfer(ctx context.Context, userID int64, request TransferRequest) error {
	if err := s.validate(); err != nil {
		return err
	}
	if userID <= 0 {
		return fmt.Errorf("user ID must be positive")
	}
	if err := blockchain.ValidateAccountAddress(strings.TrimSpace(request.Recipient)); err != nil {
		return fmt.Errorf("invalid recipient: %w", err)
	}
	amount, ok := new(big.Int).SetString(strings.TrimSpace(request.Amount), 10)
	if !ok || amount.Sign() <= 0 {
		return fmt.Errorf("amount must be a positive integer in raw Nano units")
	}
	user, err := s.getTransferUser(ctx, userID)
	if err != nil {
		return err
	}
	balanceRaw, err := s.blockchain.GetAccountBalance(ctx, user.NanoAccount)
	if err != nil {
		return fmt.Errorf("get transfer balance: %w", err)
	}
	balance, ok := new(big.Int).SetString(strings.TrimSpace(balanceRaw), 10)
	if !ok || balance.Sign() < 0 {
		return fmt.Errorf("Nano node returned an invalid account balance")
	}
	if balance.Cmp(amount) < 0 {
		return fmt.Errorf("insufficient balance")
	}
	return nil
}

// GenerateWork generates work for the user's current account frontier.
func (s *TransferService) GenerateWork(ctx context.Context, userID int64) (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	user, err := s.getTransferUser(ctx, userID)
	if err != nil {
		return "", err
	}
	info, err := s.blockchain.GetAccountInfo(ctx, user.NanoAccount, false)
	if err != nil {
		return "", fmt.Errorf("get transfer account info: %w", err)
	}
	if info == nil || strings.TrimSpace(info.Frontier) == "" {
		return "", fmt.Errorf("Nano node returned empty account frontier")
	}
	work, err := s.blockchain.GenerateWork(ctx, strings.TrimSpace(info.Frontier))
	if err != nil {
		return "", fmt.Errorf("generate transfer work: %w", err)
	}
	return work, nil
}

// SendTransaction submits a fully signed block after validating transfer intent
// and matching its sender, recipient, and balance delta to the request. Signing
// and key custody are outside the backend; the node performs final validation.
func (s *TransferService) SendTransaction(ctx context.Context, userID int64, request TransferRequest, block blockchain.Block) (string, error) {
	if err := s.ValidateTransfer(ctx, userID, request); err != nil {
		return "", err
	}
	user, err := s.getTransferUser(ctx, userID)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(strings.TrimSpace(block.Account), user.NanoAccount) {
		return "", fmt.Errorf("signed block account does not match user's Nano account")
	}
	if !strings.EqualFold(strings.TrimSpace(block.LinkAsAccount), strings.TrimSpace(request.Recipient)) {
		return "", fmt.Errorf("signed block recipient does not match transfer recipient")
	}
	amount, ok := new(big.Int).SetString(strings.TrimSpace(request.Amount), 10)
	if !ok || amount.Sign() <= 0 {
		return "", fmt.Errorf("amount must be a positive integer in raw Nano units")
	}
	newBalance, ok := new(big.Int).SetString(strings.TrimSpace(block.Balance), 10)
	if !ok || newBalance.Sign() < 0 {
		return "", fmt.Errorf("signed block balance must be a non-negative integer")
	}
	previousBalanceRaw, err := s.blockchain.GetAccountBalance(ctx, user.NanoAccount)
	if err != nil {
		return "", fmt.Errorf("get transfer balance: %w", err)
	}
	previousBalance, ok := new(big.Int).SetString(strings.TrimSpace(previousBalanceRaw), 10)
	if !ok || previousBalance.Sign() < 0 {
		return "", fmt.Errorf("Nano node returned an invalid account balance")
	}
	if new(big.Int).Sub(previousBalance, newBalance).Cmp(amount) != 0 {
		return "", fmt.Errorf("signed block balance does not match transfer amount")
	}
	hash, err := s.blockchain.SendTransaction(ctx, block)
	if err != nil {
		return "", fmt.Errorf("send transfer: %w", err)
	}
	if err := s.RecordTransaction(ctx, userID, hash); err != nil {
		return hash, err
	}
	return hash, nil
}

// RecordTransaction persists the block hash returned by Nano RPC.
func (s *TransferService) RecordTransaction(ctx context.Context, userID int64, hash string) error {
	if err := s.validate(); err != nil {
		return err
	}
	if userID <= 0 {
		return fmt.Errorf("user ID must be positive")
	}
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return fmt.Errorf("transaction hash is required")
	}
	transaction := models.Transaction{UserID: userID, Hash: hash}
	if err := s.transactions.CreateTransaction(ctx, &transaction); err != nil {
		return fmt.Errorf("record transfer transaction: %w", err)
	}
	return nil
}

// VerifyTransaction reports whether the Nano node recognizes the block.
func (s *TransferService) VerifyTransaction(ctx context.Context, hash string) (bool, error) {
	if err := s.validate(); err != nil {
		return false, err
	}
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return false, fmt.Errorf("transaction hash is required")
	}
	verified, err := s.blockchain.VerifyBlock(ctx, hash)
	if err != nil {
		return false, fmt.Errorf("verify transfer transaction: %w", err)
	}
	return verified, nil
}

func (s *TransferService) getTransferUser(ctx context.Context, userID int64) (models.User, error) {
	if userID <= 0 {
		return models.User{}, fmt.Errorf("user ID must be positive")
	}
	user, err := s.users.GetUserByID(ctx, userID)
	if err != nil {
		return models.User{}, fmt.Errorf("get transfer user: %w", err)
	}
	user.NanoAccount = strings.TrimSpace(user.NanoAccount)
	if user.NanoAccount == "" {
		return models.User{}, fmt.Errorf("user %d has no Nano account configured", userID)
	}
	return user, nil
}

func (s *TransferService) validate() error {
	if s == nil || s.users == nil || s.transactions == nil || s.blockchain == nil {
		return fmt.Errorf("transfer service is not initialized")
	}
	return nil
}

var _ TransferUserStore = (*repositories.UserRepository)(nil)
var _ TransferStore = (*repositories.TransactionRepository)(nil)
var _ NanoTransferClient = (*blockchain.Client)(nil)
