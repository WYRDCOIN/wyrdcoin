package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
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
