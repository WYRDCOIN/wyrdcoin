package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/blockchain"
)

func TestPrepareAndSubmitTransferIntent(t *testing.T) {
	service, user, nano, store := newTransferServiceFixture(t)
	nano.info.RepresentativeBlock = validTransferRecipient
	template, err := service.PrepareTransfer(context.Background(), user.ID, "nano_sender", TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatalf("PrepareTransfer() error = %v", err)
	}
	if template == nil || template.TransferID == "" || template.WorkRoot != nano.info.Frontier || template.Block.Account != "nano_sender" || template.Block.Previous != nano.info.Frontier || template.Block.Balance != "60" || template.Block.LinkAsAccount != validTransferRecipient || template.Block.Signature != "" || template.Block.Work != "" {
		t.Fatalf("prepared template = %+v", template)
	}
	if len(template.TransferID) < 40 {
		t.Errorf("transfer ID length = %d, want high-entropy opaque token", len(template.TransferID))
	}
	if !time.Now().Before(template.ExpiresAt) || template.ExpiresAt.Sub(time.Now()) > defaultTransferIntentTTL {
		t.Errorf("template expiry = %v", template.ExpiresAt)
	}
	if nano.gotWorkRoot != "" {
		t.Errorf("PrepareTransfer unexpectedly asked server to generate work for %q", nano.gotWorkRoot)
	}

	got, err := service.SubmitPreparedTransfer(context.Background(), user.ID, "nano_sender", template.TransferID, "signature", "work")
	if err != nil {
		t.Fatalf("SubmitPreparedTransfer() error = %v", err)
	}
	if got != nano.hash || nano.gotBlock.Account != "nano_sender" || nano.gotBlock.Previous != nano.info.Frontier || nano.gotBlock.Balance != "60" || nano.gotBlock.LinkAsAccount != validTransferRecipient || nano.gotBlock.Signature != "signature" || nano.gotBlock.Work != "work" {
		t.Errorf("submitted hash/block = %q %+v", got, nano.gotBlock)
	}
	if len(store.transactions) != 1 || store.transactions[0].Hash != nano.hash || store.transactions[0].UserID != user.ID {
		t.Errorf("transactions = %+v", store.transactions)
	}
	if _, err := service.SubmitPreparedTransfer(context.Background(), user.ID, "nano_sender", template.TransferID, "signature", "work"); !errors.Is(err, ErrTransferIntentUnavailable) {
		t.Errorf("replay error = %v, want ErrTransferIntentUnavailable", err)
	}
}

func TestTransferIntentRejectsWrongUserAccountAndStaleFrontier(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	nano.info.RepresentativeBlock = validTransferRecipient
	template, err := service.PrepareTransfer(context.Background(), user.ID, "nano_sender", TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatalf("PrepareTransfer() error = %v", err)
	}
	if _, err := service.SubmitPreparedTransfer(context.Background(), user.ID, "nano_other", template.TransferID, "sig", "work"); !errors.Is(err, ErrTransferIntentUnavailable) {
		t.Errorf("wrong account error = %v", err)
	}
	if _, err := service.SubmitPreparedTransfer(context.Background(), user.ID+1, "nano_sender", template.TransferID, "sig", "work"); !errors.Is(err, ErrTransferIntentUnavailable) {
		t.Errorf("wrong user error = %v", err)
	}
	nano.info.Frontier = strings.Repeat("b", 64)
	if _, err := service.SubmitPreparedTransfer(context.Background(), user.ID, "nano_sender", template.TransferID, "sig", "work"); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Errorf("stale frontier error = %v", err)
	}
}

func TestSubmitPreparedTransferRejectsAndDeletesExpiredIntent(t *testing.T) {
	service, user, nano, store := newTransferServiceFixture(t)
	ctx := t.Context()
	const account = "nano_sender"
	template, err := service.PrepareTransfer(ctx, user.ID, account, TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatal(err)
	}
	hash := hashTransferID(template.TransferID)
	database := service.usersDatabase()
	// Backdate the real SQLite record so this test never waits for expiry.
	result, err := database.ExecContext(ctx, `UPDATE transfer_intents SET expires_at = ? WHERE token_hash = ?`, "2000-01-01T00:00:00Z", hash)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := result.RowsAffected(); err != nil || rows != 1 {
		t.Fatalf("backdated %d intents (%v), want 1", rows, err)
	}
	nano.infoErr = errors.New("expired intents should not need an account lookup")
	if got, err := service.SubmitPreparedTransfer(ctx, user.ID, account, template.TransferID, "signature", "work"); got != "" || !errors.Is(err, ErrTransferIntentUnavailable) {
		t.Fatalf("expired submission = (%q, %v), want ErrTransferIntentUnavailable", got, err)
	}
	if nano.gotBlock.Account != "" || len(store.transactions) != 0 {
		t.Fatal("expired intent was submitted or recorded")
	}
	var remaining int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_intents WHERE token_hash = ?`, hash).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("expired intent rows = %d (%v), want 0", remaining, err)
	}
}

func TestSubmitPreparedTransferRejectsChangedBalanceWithSameFrontier(t *testing.T) {
	service, user, nano, store := newTransferServiceFixture(t)
	ctx := t.Context()
	const account = "nano_sender"
	template, err := service.PrepareTransfer(ctx, user.ID, account, TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatal(err)
	}
	nano.info.Balance = "99"
	if _, err := service.SubmitPreparedTransfer(ctx, user.ID, account, template.TransferID, "signature", "work"); err == nil || !strings.Contains(err.Error(), "account balance changed") {
		t.Fatalf("submission with changed balance error = %v", err)
	}
	if nano.gotBlock.Account != "" || len(store.transactions) != 0 {
		t.Fatal("stale intent was submitted or recorded")
	}
	// Rejection happened before the intent was consumed.
	nano.info.Balance = "100"
	if got, err := service.SubmitPreparedTransfer(ctx, user.ID, account, template.TransferID, "signature", "work"); err != nil || got != nano.hash {
		t.Fatalf("submission after restoring balance = (%q, %v), want %q", got, err, nano.hash)
	}
}

func TestSubmitPreparedTransferCannotReplayAfterRecordingFailure(t *testing.T) {
	service, user, nano, store := newTransferServiceFixture(t)
	ctx := t.Context()
	const account = "nano_sender"
	template, err := service.PrepareTransfer(ctx, user.ID, account, TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatal(err)
	}
	recordErr := errors.New("transaction store unavailable")
	store.err = recordErr
	if got, err := service.SubmitPreparedTransfer(ctx, user.ID, account, template.TransferID, "signature", "work"); got != nano.hash || !errors.Is(err, recordErr) {
		t.Fatalf("submission with recording failure = (%q, %v), want %q and recording error", got, err, nano.hash)
	}
	if nano.gotBlock.Signature != "signature" {
		t.Fatal("block was never sent to the node")
	}
	nano.gotBlock.Account = ""
	store.err = nil
	if _, err := service.SubmitPreparedTransfer(ctx, user.ID, account, template.TransferID, "signature", "work"); !errors.Is(err, ErrTransferIntentUnavailable) {
		t.Fatalf("replay error = %v, want ErrTransferIntentUnavailable", err)
	}
	if nano.gotBlock.Account != "" || len(store.transactions) != 0 {
		t.Fatal("replay sent or recorded the block again")
	}
}

func TestPrepareTransferReportsUnfundedSender(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	for _, message := range []string{"Account not found", "Account not found in corrupt index"} {
		nano.infoErr = &blockchain.RPCError{Message: message}
		_, err := service.PrepareTransfer(context.Background(), user.ID, user.NanoAccount, TransferRequest{Recipient: validTransferRecipient, Amount: "1"})
		if err == nil || errors.Is(err, ErrSenderUnopened) != (message == "Account not found") {
			t.Errorf("PrepareTransfer with node error %q returned %v", message, err)
		}
	}
}

func TestPrepareTransferValidatesOwnershipAndBalance(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	nano.info.RepresentativeBlock = validTransferRecipient
	if _, err := service.PrepareTransfer(context.Background(), user.ID, "nano_other", TransferRequest{Recipient: validTransferRecipient, Amount: "1"}); err == nil {
		t.Fatal("PrepareTransfer() accepted unowned account")
	}
	if _, err := service.PrepareTransfer(context.Background(), user.ID, "nano_sender", TransferRequest{Recipient: validTransferRecipient, Amount: "101"}); err == nil || !strings.Contains(err.Error(), "insufficient balance") {
		t.Errorf("insufficient-balance error = %v", err)
	}
}

func TestTransferIntentStoreNeedsDatabase(t *testing.T) {
	store := &transferIntentStore{}
	if _, err := store.get(context.Background(), "hash", 1); err == nil {
		t.Fatal("get without database returned nil error")
	}
}
