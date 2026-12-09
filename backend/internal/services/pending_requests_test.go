package services

import (
	"context"
	"testing"
	"time"
)

type recordingNotifier struct {
	notified []int64
}

func (n *recordingNotifier) Notify(userID int64) {
	n.notified = append(n.notified, userID)
}

func insertClaimIntent(t *testing.T, service *TransferService, userID int64, account, reference, amount string, expires time.Time) {
	t.Helper()
	database := service.usersDatabase()
	if database == nil {
		t.Fatal("transfer intent storage is unavailable")
	}
	if _, err := database.ExecContext(context.Background(),
		`INSERT INTO claim_intents (token_hash, user_id, account, source_reference, amount, block_json, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"claim-token-hash", userID, account, reference, amount, "{}", expires.UnixMilli()); err != nil {
		t.Fatalf("insert claim intent: %v", err)
	}
}

func TestListPendingRequestsReportsTransfersAndClaims(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	nano.info.RepresentativeBlock = validTransferRecipient
	ctx := context.Background()

	pending, err := service.ListPendingRequests(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListPendingRequests() error = %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending = %+v, want empty", pending)
	}

	template, err := service.PrepareTransfer(ctx, user.ID, " nano_sender ", TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatalf("PrepareTransfer() error = %v", err)
	}
	claimExpiry := time.Now().UTC().Add(4 * time.Minute).Truncate(time.Millisecond)
	insertClaimIntent(t, service, user.ID, "nano_sender", "source-ref", "30", claimExpiry)

	pending, err = service.ListPendingRequests(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListPendingRequests() error = %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("pending = %+v, want transfer then claim", pending)
	}
	transfer := pending[0]
	if transfer.Type != "transfer" || transfer.Account != "nano_sender" || transfer.Recipient != validTransferRecipient || transfer.Amount != "40" || !transfer.ExpiresAt.Equal(template.ExpiresAt) {
		t.Errorf("transfer pending = %+v", transfer)
	}
	claim := pending[1]
	if claim.Type != "claim" || claim.Account != "nano_sender" || claim.SourceReference != "source-ref" || claim.Amount != "30" || !claim.ExpiresAt.Equal(claimExpiry) || claim.Recipient != "" {
		t.Errorf("claim pending = %+v", claim)
	}

	// Consumed transfers disappear from the pending list.
	if _, err := service.SubmitPreparedTransfer(ctx, user.ID, "nano_sender", template.TransferID, "signature", "work"); err != nil {
		t.Fatalf("SubmitPreparedTransfer() error = %v", err)
	}
	pending, err = service.ListPendingRequests(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListPendingRequests() error = %v", err)
	}
	if len(pending) != 1 || pending[0].Type != "claim" {
		t.Fatalf("pending after submit = %+v, want only the claim", pending)
	}

	// Expired intents are filtered even before pruning.
	expired := time.Now().UTC().Add(-time.Minute)
	database := service.usersDatabase()
	if _, err := database.ExecContext(ctx, `UPDATE claim_intents SET expires_at = ? WHERE user_id = ?`, expired.UnixMilli(), user.ID); err != nil {
		t.Fatalf("expire claim intent: %v", err)
	}
	pending, err = service.ListPendingRequests(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListPendingRequests() error = %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending after expiry = %+v, want empty", pending)
	}
}

func TestListPendingRequestsValidatesInput(t *testing.T) {
	service, _, _, _ := newTransferServiceFixture(t)
	if _, err := service.ListPendingRequests(context.Background(), 0); err == nil {
		t.Error("ListPendingRequests(0) error = nil, want validation error")
	}
}

func TestTransferServiceNotifiesLiveNotifier(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	nano.info.RepresentativeBlock = validTransferRecipient
	notifier := &recordingNotifier{}
	service.SetLiveNotifier(notifier)
	ctx := context.Background()

	template, err := service.PrepareTransfer(ctx, user.ID, "nano_sender", TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatalf("PrepareTransfer() error = %v", err)
	}
	if len(notifier.notified) != 1 || notifier.notified[0] != user.ID {
		t.Fatalf("notified after prepare = %v, want one notification", notifier.notified)
	}

	if _, err := service.SubmitPreparedTransfer(ctx, user.ID, "nano_sender", template.TransferID, "signature", "work"); err != nil {
		t.Fatalf("SubmitPreparedTransfer() error = %v", err)
	}
	if len(notifier.notified) != 2 || notifier.notified[1] != user.ID {
		t.Fatalf("notified after submit = %v, want two notifications", notifier.notified)
	}

	// A nil notifier disables notifications without breaking operations.
	service.SetLiveNotifier(nil)
	template, err = service.PrepareTransfer(ctx, user.ID, "nano_sender", TransferRequest{Recipient: validTransferRecipient, Amount: "10"})
	if err != nil {
		t.Fatalf("PrepareTransfer() error = %v", err)
	}
	if len(notifier.notified) != 2 {
		t.Fatalf("notified after disabling = %v, want no new notifications", notifier.notified)
	}
}
