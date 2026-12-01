package services

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/db/migrations"
	"github.com/wyrdcoin/backend/internal/db/repositories"
	"github.com/wyrdcoin/backend/internal/models"
)

type walletStoreFixture struct {
	transactions []models.Transaction
	err          error
}

func (f *walletStoreFixture) GetTransactionsByUser(_ context.Context, userID int64) ([]models.Transaction, error) {
	if f.err != nil {
		return nil, f.err
	}
	filtered := make([]models.Transaction, 0)
	for _, transaction := range f.transactions {
		if transaction.UserID == userID {
			filtered = append(filtered, transaction)
		}
	}
	return filtered, nil
}

type walletNanoFixture struct {
	balance     string
	balanceErr  error
	history     *blockchain.AccountHistory
	historyErr  error
	info        *blockchain.AccountInfo
	infoErr     error
	gotAccount  string
	gotCount    int
	gotOffset   string
	repIncluded bool
}

func (f *walletNanoFixture) GetAccountBalance(_ context.Context, account string) (string, error) {
	f.gotAccount = account
	return f.balance, f.balanceErr
}

func (f *walletNanoFixture) GetAccountFunds(_ context.Context, _ string) (blockchain.AccountFunds, error) {
	return blockchain.AccountFunds{Balance: "900719925474099312345", Incoming: "40"}, nil
}

func (f *walletNanoFixture) GetIncoming(context.Context, string, int, uint32) ([]blockchain.IncomingTransfer, error) {
	return nil, nil
}

func (f *walletNanoFixture) GetAccountHistory(_ context.Context, account string, count int, offset string) (*blockchain.AccountHistory, error) {
	f.gotAccount, f.gotCount, f.gotOffset = account, count, offset
	return f.history, f.historyErr
}

func (f *walletNanoFixture) GetAccountInfo(_ context.Context, account string, representative bool) (*blockchain.AccountInfo, error) {
	f.gotAccount, f.repIncluded = account, representative
	return f.info, f.infoErr
}

type walletUserStoreFixture struct {
	user models.User
	err  error
}

func (f *walletUserStoreFixture) GetUserByID(_ context.Context, id int64) (models.User, error) {
	if f.err != nil {
		return models.User{}, f.err
	}
	if f.user.ID != id {
		return models.User{}, sql.ErrNoRows
	}
	return f.user, nil
}

func newWalletServiceTestFixture(t *testing.T) (*WalletService, models.User, *walletNanoFixture, *walletStoreFixture) {
	t.Helper()
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "wallet.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Up(database); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	users, err := repositories.NewUserRepository(database)
	if err != nil {
		t.Fatalf("create user repository: %v", err)
	}
	transactions := &walletStoreFixture{}
	user := models.User{DiscordID: "wallet-user", NanoAccount: " nano_test_account "}
	if err := users.CreateUser(context.Background(), &user); err != nil {
		t.Fatalf("create wallet user: %v", err)
	}
	nano := &walletNanoFixture{}
	service, err := NewWalletService(users, transactions, nano)
	if err != nil {
		t.Fatalf("create wallet service: %v", err)
	}
	return service, user, nano, transactions
}

func TestWalletServiceGetBalance(t *testing.T) {
	service, user, nano, _ := newWalletServiceTestFixture(t)
	nano.balance = "123456789"
	got, err := service.GetBalance(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetBalance() error = %v", err)
	}
	if got != "123456789" || nano.gotAccount != "nano_test_account" {
		t.Errorf("GetBalance() = %q for account %q, want raw balance and normalized account", got, nano.gotAccount)
	}
}

func TestWalletServiceGetTransactionHistory(t *testing.T) {
	service, user, nano, _ := newWalletServiceTestFixture(t)
	want := &blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{{Type: "receive", Hash: "block"}}, Offset: "next"}
	nano.history = want
	got, err := service.GetTransactionHistory(context.Background(), user.ID, 10, " cursor ")
	if err != nil {
		t.Fatalf("GetTransactionHistory() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetTransactionHistory() = %#v, want %#v", got, want)
	}
	if nano.gotAccount != "nano_test_account" || nano.gotCount != 10 || nano.gotOffset != "cursor" {
		t.Errorf("GetTransactionHistory() requested account/count/offset = %q/%d/%q", nano.gotAccount, nano.gotCount, nano.gotOffset)
	}
}

func TestWalletServiceGetWalletFundsAddsExactly(t *testing.T) {
	service, user, _, _ := newWalletServiceTestFixture(t)
	funds, err := service.GetWalletFunds(t.Context(), user.ID)
	want := WalletFunds{ID: user.NanoAccount, Balance: "900719925474099312345", Incoming: "40", Total: "900719925474099312385"}
	if err != nil || funds != want {
		t.Fatalf("wallet funds = %+v, %v; want %+v", funds, err, want)
	}
}

func TestWalletServiceGetWalletInfo(t *testing.T) {
	service, user, nano, _ := newWalletServiceTestFixture(t)
	nano.info = &blockchain.AccountInfo{Frontier: "frontier", Balance: "5", RepresentativeBlock: "rep"}
	got, err := service.GetWalletInfo(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetWalletInfo() error = %v", err)
	}
	if got.Account != "nano_test_account" || got.Frontier != "frontier" || got.Balance != "5" || !nano.repIncluded {
		t.Errorf("GetWalletInfo() = %#v; representative requested = %t", got, nano.repIncluded)
	}
}

func TestWalletServiceUnopenedAccount(t *testing.T) {
	service, user, nano, _ := newWalletServiceTestFixture(t)
	nano.infoErr = &blockchain.RPCError{Message: "Account not found"}
	nano.historyErr = nano.infoErr
	info, err := service.GetWalletInfo(t.Context(), user.ID)
	if err != nil || info.Account != user.NanoAccount || info.Balance != "0" {
		t.Fatalf("unopened account info = %+v, %v", info, err)
	}
	history, err := service.GetTransactionHistory(t.Context(), user.ID, 1, "")
	if err != nil || history.Entries == nil || len(history.Entries) != 0 || history.Offset != "" {
		t.Fatalf("unopened account history = %+v, %v", history, err)
	}
	nano.infoErr = &blockchain.RPCError{Message: "Account not found in corrupt index"}
	if _, err := service.GetWalletInfo(t.Context(), user.ID); err == nil {
		t.Fatal("an unexpected RPC message was treated as a zero balance")
	}
}

func TestWalletServiceGetRecordedTransactions(t *testing.T) {
	service, user, _, walletStore := newWalletServiceTestFixture(t)
	want := []models.Transaction{{UserID: user.ID, Hash: "block-a"}, {UserID: user.ID, Hash: "block-b"}}
	walletStore.transactions = want
	got, err := service.GetRecordedTransactions(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetRecordedTransactions() error = %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("GetRecordedTransactions() returned %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i].Hash != want[i].Hash || got[i].UserID != want[i].UserID {
			t.Errorf("GetRecordedTransactions()[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestWalletServicePropagatesErrorsAndValidatesAccount(t *testing.T) {
	service, user, nano, _ := newWalletServiceTestFixture(t)
	failure := errors.New("Nano node unavailable")
	nano.balanceErr = failure
	if _, err := service.GetBalance(context.Background(), user.ID); !errors.Is(err, failure) {
		t.Errorf("GetBalance() error = %v, want wrapped Nano error", err)
	}
	nano.balanceErr = nil
	nano.historyErr = failure
	if _, err := service.GetTransactionHistory(context.Background(), user.ID, 2, ""); !errors.Is(err, failure) {
		t.Errorf("GetTransactionHistory() error = %v, want wrapped Nano error", err)
	}
	nano.historyErr = nil
	nano.infoErr = failure
	if _, err := service.GetWalletInfo(context.Background(), user.ID); !errors.Is(err, failure) {
		t.Errorf("GetWalletInfo() error = %v, want wrapped Nano error", err)
	}

	if _, err := service.GetTransactionHistory(context.Background(), user.ID, 0, ""); err == nil {
		t.Error("GetTransactionHistory(invalid count) error = nil, want error")
	}
	if _, err := service.GetBalance(context.Background(), 0); err == nil {
		t.Error("GetBalance(invalid user ID) error = nil, want error")
	}
	if _, err := service.GetBalance(context.Background(), user.ID+100); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetBalance(missing user) error = %v, want sql.ErrNoRows", err)
	}

	nanoUserStore := &walletUserStoreFixture{user: models.User{ID: user.ID, NanoAccount: ""}}
	serviceWithoutAccount, err := NewWalletService(nanoUserStore, service.transactions, nano)
	if err != nil {
		t.Fatalf("NewWalletService(unconfigured user) error = %v", err)
	}
	if _, err := serviceWithoutAccount.GetBalance(context.Background(), user.ID); err == nil || !strings.Contains(err.Error(), "no Nano account configured") {
		t.Errorf("GetBalance(unconfigured account) error = %v, want configuration error", err)
	}
}

func TestNewWalletServiceRejectsMissingDependencies(t *testing.T) {
	service, _, nano, _ := newWalletServiceTestFixture(t)
	if _, err := NewWalletService(nil, service.transactions, nano); err == nil {
		t.Error("NewWalletService(nil users) error = nil, want error")
	}
	if _, err := NewWalletService(service.users, nil, nano); err == nil {
		t.Error("NewWalletService(nil transactions) error = nil, want error")
	}
	if _, err := NewWalletService(service.users, service.transactions, nil); err == nil {
		t.Error("NewWalletService(nil Nano client) error = nil, want error")
	}
	var nilService *WalletService
	if _, err := nilService.GetBalance(context.Background(), 1); err == nil {
		t.Error("nil WalletService.GetBalance() error = nil, want error")
	}
}
