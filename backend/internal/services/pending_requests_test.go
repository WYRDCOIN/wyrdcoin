package services

import (
	"context"
	"strings"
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

func TestListPendingRequestsCollapsesDuplicateIntents(t *testing.T) {
	service, user, nano, _ := newTransferServiceFixture(t)
	nano.info.RepresentativeBlock = validTransferRecipient
	ctx := context.Background()

	// Prepare two intents for the same transfer action, as happens when a
	// client prepares again after a reload or a lost submission response.
	first, err := service.PrepareTransfer(ctx, user.ID, "nano_sender", TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatalf("PrepareTransfer() error = %v", err)
	}
	second, err := service.PrepareTransfer(ctx, user.ID, "nano_sender", TransferRequest{Recipient: validTransferRecipient, Amount: "40"})
	if err != nil {
		t.Fatalf("PrepareTransfer() error = %v", err)
	}
	// Prepare a claim intent for one source twice as well. Claims require a
	// valid account address, so use the dedicated claim fixture account.
	if _, err := service.usersDatabase().ExecContext(ctx, `UPDATE users SET nano_account = ? WHERE id = ?`, claimAccount, user.ID); err != nil {
		t.Fatal(err)
	}
	ledger := &claimLedgerFixture{transferNanoFixture: nano, amount: "30"}
	service.blockchain = ledger
	reference := strings.Repeat("cd", 32)
	claimFirst, err := service.PrepareClaim(ctx, user.ID, claimAccount, reference)
	if err != nil {
		t.Fatalf("PrepareClaim() error = %v", err)
	}
	claimSecond, err := service.PrepareClaim(ctx, user.ID, claimAccount, strings.ToUpper(reference))
	if err != nil {
		t.Fatalf("PrepareClaim() error = %v", err)
	}

	pending, err := service.ListPendingRequests(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListPendingRequests() error = %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("pending = %+v, want one transfer and one claim", pending)
	}
	if pending[0].Type != "transfer" || pending[0].Recipient != validTransferRecipient {
		t.Errorf("pending[0] = %+v, want the transfer", pending[0])
	}
	if pending[1].Type != "claim" || pending[1].SourceReference != strings.ToUpper(reference) {
		t.Errorf("pending[1] = %+v, want the claim", pending[1])
	}
	// The newest prepare wins so the dashboard shows the live expiry.
	if !pending[0].ExpiresAt.Equal(second.ExpiresAt) {
		t.Errorf("transfer expiry = %v, want the newest %v", pending[0].ExpiresAt, second.ExpiresAt)
	}
	if !pending[1].ExpiresAt.Equal(claimSecond.ExpiresAt) {
		t.Errorf("claim expiry = %v, want the newest %v", pending[1].ExpiresAt, claimSecond.ExpiresAt)
	}
	if first.TransferID == second.TransferID || claimFirst.ClaimID == claimSecond.ClaimID {
		t.Fatal("expected distinct intent IDs")
	}
}

func TestDedupePendingRequestsKeepsFirstSeenOrder(t *testing.T) {
	base := time.Now().UTC()
	pending := []PendingRequest{
		{Type: "claim", Account: "acct_a", SourceReference: strings.Repeat("b", 64), Amount: "10", ExpiresAt: base.Add(time.Minute)},
		{Type: "transfer", Account: "acct_a", Recipient: validTransferRecipient, Amount: "20", ExpiresAt: base.Add(2 * time.Minute)},
		{Type: "claim", Account: "acct_a", SourceReference: strings.ToUpper(strings.Repeat("b", 64)), Amount: "10", ExpiresAt: base.Add(3 * time.Minute)},
		{Type: "transfer", Account: "acct_b", Recipient: validTransferRecipient, Amount: "30", ExpiresAt: base.Add(time.Minute)},
	}
	got := dedupePendingRequests(pending)
	if len(got) != 3 {
		t.Fatalf("deduped = %+v, want 3 entries", got)
	}
	if got[0].Type != "claim" || !got[0].ExpiresAt.Equal(base.Add(3*time.Minute)) {
		t.Errorf("got[0] = %+v, want the newest claim", got[0])
	}
	if got[1].Type != "transfer" || got[1].Account != "acct_a" {
		t.Errorf("got[1] = %+v, want the first transfer", got[1])
	}
	if got[2].Type != "transfer" || got[2].Account != "acct_b" {
		t.Errorf("got[2] = %+v, want acct_b's transfer", got[2])
	}
	// Entries with no stable target are never dropped.
	odd := []PendingRequest{{Type: "weird", Account: "acct_a", Amount: "1"}}
	if got := dedupePendingRequests(odd); len(got) != 1 {
		t.Fatalf("dedupePendingRequests(odd) = %+v, want 1 entry", got)
	}
}
