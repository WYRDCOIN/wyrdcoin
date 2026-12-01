// Package services contains business logic.
package services

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"strings"

	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/db/repositories"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/models"
)

// WalletUserStore provides the user lookup required by WalletService.
type WalletUserStore interface {
	GetUserByID(ctx context.Context, id int64) (models.User, error)
}

// WalletStore provides local transaction history for a user's wallet.
type WalletStore interface {
	GetTransactionsByUser(ctx context.Context, userID int64) ([]models.Transaction, error)
}

// NanoAccountClient provides read-only account operations required by WalletService.
type NanoAccountClient interface {
	GetAccountBalance(ctx context.Context, account string) (string, error)
	GetAccountFunds(ctx context.Context, account string) (blockchain.AccountFunds, error)
	GetIncoming(ctx context.Context, account string, count int, offset uint32) ([]blockchain.IncomingTransfer, error)
	GetAccountHistory(ctx context.Context, account string, count int, offset string) (*blockchain.AccountHistory, error)
	GetAccountInfo(ctx context.Context, account string, representative bool) (*blockchain.AccountInfo, error)
}

// WalletService combines a user's configured Nano account with on-chain and
// locally recorded wallet data.
type WalletService struct {
	users        WalletUserStore
	transactions WalletStore
	blockchain   NanoAccountClient
}

// NewWalletService constructs a wallet service backed by user and transaction
// repositories and a Nano RPC client.
func NewWalletService(users WalletUserStore, transactions WalletStore, nano NanoAccountClient) (*WalletService, error) {
	if users == nil {
		return nil, fmt.Errorf("user repository is required")
	}
	if transactions == nil {
		return nil, fmt.Errorf("transaction repository is required")
	}
	if nano == nil {
		return nil, fmt.Errorf("Nano account client is required")
	}
	return &WalletService{users: users, transactions: transactions, blockchain: nano}, nil
}

// WalletInfo contains account metadata returned by the Nano node.
type WalletInfo struct {
	Account string `json:"account"`
	*blockchain.AccountInfo
}

// GetBalance returns the raw-unit balance for the user's configured Nano account.
func (s *WalletService) GetBalance(ctx context.Context, userID int64) (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	user, err := s.getWalletUser(ctx, userID)
	if err != nil {
		return "", err
	}
	balance, err := s.blockchain.GetAccountBalance(ctx, user.NanoAccount)
	if err != nil {
		return "", fmt.Errorf("get wallet balance: %w", err)
	}
	return balance, nil
}

// GetTransactionHistory returns Nano account history for the user's configured
// account. count must be positive; head is the optional node starting block hash.
func (s *WalletService) GetTransactionHistory(ctx context.Context, userID int64, count int, head string) (*blockchain.AccountHistory, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if count <= 0 {
		return nil, fmt.Errorf("transaction history count must be positive, got %d", count)
	}
	user, err := s.getWalletUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	history, err := s.blockchain.GetAccountHistory(ctx, user.NanoAccount, count, strings.TrimSpace(head))
	if blockchain.IsUnopenedAccount(err) {
		return &blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get wallet transaction history: %w", err)
	}
	return history, nil
}

// WalletFunds is the public account and its confirmed raw-unit amounts.
type WalletFunds struct {
	ID       string `json:"id"`
	Balance  string `json:"balance"`
	Incoming string `json:"incoming"`
	Total    string `json:"total"`
}

func (s *WalletService) GetWalletFunds(ctx context.Context, userID int64) (WalletFunds, error) {
	if err := s.validate(); err != nil {
		return WalletFunds{}, err
	}
	user, err := s.getWalletUser(ctx, userID)
	if err != nil {
		return WalletFunds{}, err
	}
	funds, err := s.blockchain.GetAccountFunds(ctx, user.NanoAccount)
	if err != nil {
		return WalletFunds{}, err
	}
	balance, balanceOK := new(big.Int).SetString(funds.Balance, 10)
	incoming, incomingOK := new(big.Int).SetString(funds.Incoming, 10)
	if !balanceOK || !incomingOK || balance.Sign() < 0 || incoming.Sign() < 0 {
		return WalletFunds{}, fmt.Errorf("invalid wallet funds amounts")
	}
	total := new(big.Int).Add(balance, incoming).String()
	return WalletFunds{ID: user.NanoAccount, Balance: funds.Balance, Incoming: funds.Incoming, Total: total}, nil
}

func (s *WalletService) GetIncoming(ctx context.Context, userID int64, account string, count int, offset uint32) ([]blockchain.IncomingTransfer, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	user, err := s.getWalletUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if account != user.NanoAccount {
		return nil, apperrors.New("account not found", http.StatusNotFound)
	}
	return s.blockchain.GetIncoming(ctx, user.NanoAccount, count, offset)
}

// GetWalletInfo returns Nano account ledger information for the user.
func (s *WalletService) GetWalletInfo(ctx context.Context, userID int64) (*WalletInfo, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	user, err := s.getWalletUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	info, err := s.blockchain.GetAccountInfo(ctx, user.NanoAccount, true)
	if blockchain.IsUnopenedAccount(err) {
		return &WalletInfo{Account: user.NanoAccount, AccountInfo: &blockchain.AccountInfo{Balance: "0"}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get wallet info: %w", err)
	}
	return &WalletInfo{Account: user.NanoAccount, AccountInfo: info}, nil
}

// GetRecordedTransactions returns locally recorded transactions for the user.
// This is useful for app-initiated transaction records; on-chain history should
// be retrieved with GetTransactionHistory.
func (s *WalletService) GetRecordedTransactions(ctx context.Context, userID int64) ([]models.Transaction, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if userID <= 0 {
		return nil, fmt.Errorf("user ID must be positive")
	}
	if _, err := s.users.GetUserByID(ctx, userID); err != nil {
		return nil, fmt.Errorf("get wallet user: %w", err)
	}
	transactions, err := s.transactions.GetTransactionsByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get recorded wallet transactions: %w", err)
	}
	return transactions, nil
}

func (s *WalletService) getWalletUser(ctx context.Context, userID int64) (models.User, error) {
	if userID <= 0 {
		return models.User{}, fmt.Errorf("user ID must be positive")
	}
	user, err := s.users.GetUserByID(ctx, userID)
	if err != nil {
		return models.User{}, fmt.Errorf("get wallet user: %w", err)
	}
	if account := strings.TrimSpace(user.NanoAccount); account == "" {
		return models.User{}, fmt.Errorf("user %d has no Nano account configured", userID)
	} else {
		user.NanoAccount = account
	}
	return user, nil
}

func (s *WalletService) validate() error {
	if s == nil || s.users == nil || s.transactions == nil || s.blockchain == nil {
		return fmt.Errorf("wallet service is not initialized")
	}
	return nil
}

var _ WalletUserStore = (*repositories.UserRepository)(nil)
var _ WalletStore = (*repositories.TransactionRepository)(nil)
var _ NanoAccountClient = (*blockchain.Client)(nil)
