package services

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/db/migrations"
	"github.com/wyrdcoin/backend/internal/db/repositories"
	"github.com/wyrdcoin/backend/internal/models"
)

const validTransferRecipient = "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"

type transferNanoFixture struct {
	balance       string
	balanceErr    error
	info          *blockchain.AccountInfo
	infoErr       error
	work          string
	workErr       error
	hash          string
	sendErr       error
	verified      bool
	verifyErr     error
	gotWorkRoot   string
	gotBlock      blockchain.Block
	gotVerifyHash string
}

func (f *transferNanoFixture) GetAccountBalance(context.Context, string) (string, error) {
	return f.balance, f.balanceErr
}
func (f *transferNanoFixture) GetAccountInfo(context.Context, string, bool) (*blockchain.AccountInfo, error) {
	return f.info, f.infoErr
}
func (f *transferNanoFixture) GenerateWork(_ context.Context, root string) (string, error) {
	f.gotWorkRoot = root
	return f.work, f.workErr
}
func (f *transferNanoFixture) TransferWorkThreshold(context.Context) (string, error) {
	return "ffc0000000000000", nil
}
func (f *transferNanoFixture) SendTransaction(_ context.Context, block blockchain.Block) (string, error) {
	f.gotBlock = block
	return f.hash, f.sendErr
}
func (f *transferNanoFixture) VerifyBlock(_ context.Context, hash string) (bool, error) {
	f.gotVerifyHash = hash
	return f.verified, f.verifyErr
}

type transferStoreFixture struct {
	transactions []models.Transaction
	err          error
}

func (f *transferStoreFixture) CreateTransaction(_ context.Context, transaction *models.Transaction) error {
	if f.err != nil {
		return f.err
	}
	f.transactions = append(f.transactions, *transaction)
	return nil
}

func newTransferServiceFixture(t *testing.T) (*TransferService, models.User, *transferNanoFixture, *transferStoreFixture) {
	t.Helper()
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "transfer.db"))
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
	user := models.User{DiscordID: "transfer-user", NanoAccount: " nano_sender "}
	if err := users.CreateUser(context.Background(), &user); err != nil {
		t.Fatalf("create transfer user: %v", err)
	}
	nano := &transferNanoFixture{balance: "100", info: &blockchain.AccountInfo{Frontier: strings.Repeat("a", 64), Balance: "100", RepresentativeBlock: strings.Repeat("b", 64)}, work: "0000000000000000", hash: "block-hash", verified: true}
	store := &transferStoreFixture{}
	service, err := NewTransferService(users, store, nano)
	if err != nil {
		t.Fatalf("create transfer service: %v", err)
	}
	return service, user, nano, store
}

func TestSetDefaultRepresentative(t *testing.T) {
	service := &TransferService{}
	if err := service.SetDefaultRepresentative(validTransferRecipient); err != nil {
		t.Fatal(err)
	}
	if service.defaultRepresentative != validTransferRecipient {
		t.Fatalf("defaultRepresentative = %q, want %q", service.defaultRepresentative, validTransferRecipient)
	}
	if err := service.SetDefaultRepresentative("not-an-account"); err == nil {
		t.Fatal("invalid representative accepted")
	}
	if service.defaultRepresentative != validTransferRecipient {
		t.Fatalf("invalid update changed defaultRepresentative to %q", service.defaultRepresentative)
	}
}

func TestTransferServiceValidateTransfer(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	request := TransferRequest{Recipient: validTransferRecipient, Amount: "40"}
	if err := service.ValidateTransfer(context.Background(), user.ID, request); err != nil {
		t.Fatalf("ValidateTransfer() error = %v", err)
	}
	for _, test := range []struct {
		name    string
		request TransferRequest
	}{
		{name: "missing recipient", request: TransferRequest{Amount: "1"}},
		{name: "invalid recipient", request: TransferRequest{Recipient: "nano_bad", Amount: "1"}},
		{name: "zero amount", request: TransferRequest{Recipient: validTransferRecipient, Amount: "0"}},
		{name: "negative amount", request: TransferRequest{Recipient: validTransferRecipient, Amount: "-1"}},
		{name: "fractional amount", request: TransferRequest{Recipient: validTransferRecipient, Amount: "1.5"}},
		{name: "non-numeric amount", request: TransferRequest{Recipient: validTransferRecipient, Amount: "abc"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := service.ValidateTransfer(context.Background(), user.ID, test.request); err == nil {
				t.Fatal("ValidateTransfer() error = nil, want validation error")
			}
		})
	}
	nano.balance = "39"
	if err := service.ValidateTransfer(context.Background(), user.ID, request); err == nil || !strings.Contains(err.Error(), "insufficient balance") {
		t.Errorf("ValidateTransfer(insufficient balance) error = %v", err)
	}
}

func TestTransferServiceGenerateWork(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	got, err := service.GenerateWork(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GenerateWork() error = %v", err)
	}
	if got != nano.work || nano.gotWorkRoot != strings.Repeat("a", 64) {
		t.Errorf("GenerateWork() = %q for root %q", got, nano.gotWorkRoot)
	}
}

func TestTransferServiceSendTransactionAndRecord(t *testing.T) {
	service, user, nano, store := newTransferServiceFixture(t)
	request := TransferRequest{Recipient: validTransferRecipient, Amount: "40"}
	block := blockchain.Block{Account: "nano_sender", LinkAsAccount: request.Recipient, Balance: "60", Signature: "signed", Work: "0000000000000000"}
	got, err := service.SendTransaction(context.Background(), user.ID, request, block)
	if err != nil {
		t.Fatalf("SendTransaction() error = %v", err)
	}
	if got != nano.hash || nano.gotBlock != block {
		t.Errorf("SendTransaction() = %q, submitted block %#v", got, nano.gotBlock)
	}
	if len(store.transactions) != 1 || store.transactions[0].UserID != user.ID || store.transactions[0].Hash != nano.hash {
		t.Errorf("recorded transactions = %#v", store.transactions)
	}
}

func TestTransferServiceSendTransactionRejectsMismatchedBlock(t *testing.T) {
	service, user, nano, store := newTransferServiceFixture(t)
	request := TransferRequest{Recipient: validTransferRecipient, Amount: "40"}
	base := blockchain.Block{Account: "nano_sender", LinkAsAccount: request.Recipient, Balance: "60", Signature: "signed", Work: "0000000000000000"}
	cases := []struct {
		name  string
		block blockchain.Block
	}{
		{name: "wrong sender", block: blockchain.Block{Account: "nano_other", LinkAsAccount: base.LinkAsAccount, Balance: base.Balance, Signature: base.Signature, Work: base.Work}},
		{name: "wrong recipient", block: blockchain.Block{Account: base.Account, LinkAsAccount: "nano_other", Balance: base.Balance, Signature: base.Signature, Work: base.Work}},
		{name: "wrong amount", block: blockchain.Block{Account: base.Account, LinkAsAccount: base.LinkAsAccount, Balance: "59", Signature: base.Signature, Work: base.Work}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := service.SendTransaction(context.Background(), user.ID, request, test.block); err == nil {
				t.Fatal("SendTransaction() error = nil, want mismatch error")
			}
		})
	}
	if len(store.transactions) != 0 || nano.gotBlock.Signature != "" {
		t.Errorf("mismatched block submitted or recorded: %#v %#v", nano.gotBlock, store.transactions)
	}
}

func TestTransferServiceRecordFailureReturnsSubmittedHash(t *testing.T) {
	service, user, nano, store := newTransferServiceFixture(t)
	store.err = errors.New("database unavailable")
	block := blockchain.Block{Account: "nano_sender", LinkAsAccount: validTransferRecipient, Balance: "60", Signature: "signed", Work: "0000000000000000"}
	got, err := service.SendTransaction(context.Background(), user.ID, TransferRequest{Recipient: validTransferRecipient, Amount: "40"}, block)
	if got != nano.hash || !errors.Is(err, store.err) {
		t.Errorf("SendTransaction() = %q, %v; want submitted hash and persistence error", got, err)
	}
}

func TestTransferServiceVerifyTransaction(t *testing.T) {
	service, _, nano, _ := newTransferServiceFixture(t)
	got, err := service.VerifyTransaction(context.Background(), " block-hash ")
	if err != nil || !got || nano.gotVerifyHash != "block-hash" {
		t.Errorf("VerifyTransaction() = %t, %v, hash %q", got, err, nano.gotVerifyHash)
	}
}

func TestTransferServicePropagatesErrorsAndValidatesDependencies(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	failure := errors.New("Nano unavailable")
	nano.balanceErr = failure
	if err := service.ValidateTransfer(context.Background(), user.ID, TransferRequest{Recipient: validTransferRecipient, Amount: "1"}); !errors.Is(err, failure) {
		t.Errorf("ValidateTransfer() error = %v", err)
	}
	nano.balanceErr = nil
	nano.infoErr = failure
	if _, err := service.GenerateWork(context.Background(), user.ID); !errors.Is(err, failure) {
		t.Errorf("GenerateWork() error = %v", err)
	}
	nano.infoErr = nil
	nano.verifyErr = failure
	if _, err := service.VerifyTransaction(context.Background(), "hash"); !errors.Is(err, failure) {
		t.Errorf("VerifyTransaction() error = %v", err)
	}
	if _, err := NewTransferService(nil, service.transactions, nano); err == nil {
		t.Error("NewTransferService(nil users) should fail")
	}
	if _, err := NewTransferService(service.users, nil, nano); err == nil {
		t.Error("NewTransferService(nil transactions) should fail")
	}
	if _, err := NewTransferService(service.users, service.transactions, nil); err == nil {
		t.Error("NewTransferService(nil Nano) should fail")
	}
	var nilService *TransferService
	if err := nilService.ValidateTransfer(context.Background(), user.ID, TransferRequest{Recipient: validTransferRecipient, Amount: "1"}); err == nil {
		t.Error("nil service should fail")
	}
}
