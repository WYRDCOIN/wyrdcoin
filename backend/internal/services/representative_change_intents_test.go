package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/blockchain"
)

func representativeChangeFixture(t *testing.T) (*TransferService, int64, *transferNanoFixture) {
	t.Helper()
	service, user, nano, _ := newTransferServiceFixture(t)
	if _, err := service.usersDatabase().ExecContext(t.Context(), `UPDATE users SET nano_account = ? WHERE id = ?`, claimAccount, user.ID); err != nil {
		t.Fatalf("set representative-change account: %v", err)
	}
	nano.info = &blockchain.AccountInfo{
		Frontier: strings.Repeat("A", 64), Balance: "100",
		RepresentativeBlock: validTransferRecipient,
	}
	return service, user.ID, nano
}

func TestPrepareAndSubmitRepresentativeChangeIntent(t *testing.T) {
	service, userID, nano := representativeChangeFixture(t)
	ctx := t.Context()
	template, err := service.PrepareRepresentativeChange(ctx, userID, claimAccount, claimAccount)
	if err != nil {
		t.Fatalf("PrepareRepresentativeChange() error = %v", err)
	}
	if template.ChangeID == "" || template.Representative != claimAccount || template.PreviousRepresentative != validTransferRecipient ||
		template.WorkRoot != nano.info.Frontier || template.Block.Type != "state" || template.Block.Subtype != "change" ||
		template.Block.Account != claimAccount || template.Block.Previous != nano.info.Frontier || template.Block.Representative != claimAccount ||
		template.Block.Balance != "100" || template.Block.Link != zeroPrevious || template.Block.Signature != "" || template.Block.Work != "" {
		t.Fatalf("representative change template = %+v", template)
	}
	if !time.Now().Before(template.ExpiresAt) || template.ExpiresAt.Sub(time.Now()) > defaultRepresentativeChangeIntentTTL {
		t.Errorf("template expiry = %v", template.ExpiresAt)
	}

	signature, work := strings.Repeat("A", 128), "0000000000000000"
	if _, err := service.SubmitRepresentativeChange(ctx, userID, claimAccount, template.ChangeID, "bad", work); !errors.Is(err, ErrInvalidRepresentativeChangeSubmission) {
		t.Fatalf("invalid signature error = %v", err)
	}
	got, err := service.SubmitRepresentativeChange(ctx, userID, claimAccount, template.ChangeID, signature, work)
	if err != nil {
		t.Fatalf("SubmitRepresentativeChange() error = %v", err)
	}
	if got != nano.hash || nano.gotBlock.Type != "state" || nano.gotBlock.Subtype != "change" || nano.gotBlock.Account != claimAccount ||
		nano.gotBlock.Representative != claimAccount || nano.gotBlock.Balance != "100" || nano.gotBlock.Link != zeroPrevious ||
		nano.gotBlock.Signature != signature || nano.gotBlock.Work != work {
		t.Errorf("submitted hash/block = %q %+v", got, nano.gotBlock)
	}
	if _, err := service.SubmitRepresentativeChange(ctx, userID, claimAccount, template.ChangeID, signature, work); !errors.Is(err, ErrRepresentativeChangeIntentUnavailable) {
		t.Errorf("replay error = %v, want unavailable intent", err)
	}
}

func TestGetRepresentativeStatusReportsConfiguredDefault(t *testing.T) {
	service, userID, nano := representativeChangeFixture(t)
	if err := service.SetDefaultRepresentative(claimAccount); err != nil {
		t.Fatal(err)
	}
	status, err := service.GetRepresentativeStatus(t.Context(), userID, claimAccount)
	if err != nil {
		t.Fatalf("GetRepresentativeStatus() error = %v", err)
	}
	if !status.Open || status.IsDefault || status.CurrentRepresentative != validTransferRecipient || status.DefaultRepresentative != claimAccount {
		t.Errorf("representative status = %+v", status)
	}
	nano.info.RepresentativeBlock = claimAccount
	status, err = service.GetRepresentativeStatus(t.Context(), userID, claimAccount)
	if err != nil || !status.IsDefault {
		t.Errorf("status for configured representative = %+v, %v", status, err)
	}
	if _, err := service.GetRepresentativeStatus(t.Context(), userID, validTransferRecipient); !errors.Is(err, ErrRepresentativeChangeAccountNotOwned) {
		t.Errorf("unowned status error = %v", err)
	}
	nano.infoErr = &blockchain.RPCError{Message: "Account not found"}
	status, err = service.GetRepresentativeStatus(t.Context(), userID, claimAccount)
	if err != nil || status.Open || status.DefaultRepresentative != claimAccount {
		t.Errorf("unopened account status = %+v, %v", status, err)
	}
}

func TestPrepareRepresentativeChangeRejectsUnownedAndUnchangedRepresentative(t *testing.T) {
	service, userID, _ := representativeChangeFixture(t)
	if _, err := service.PrepareRepresentativeChange(t.Context(), userID, validTransferRecipient, claimAccount); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Errorf("unowned account error = %v", err)
	}
	if _, err := service.PrepareRepresentativeChange(t.Context(), userID, claimAccount, validTransferRecipient); !errors.Is(err, ErrRepresentativeUnchanged) {
		t.Errorf("unchanged representative error = %v", err)
	}
	if _, err := service.PrepareRepresentativeChange(t.Context(), userID, claimAccount, "wyrd_invalid"); err == nil || !strings.Contains(err.Error(), "invalid representative") {
		t.Errorf("invalid representative error = %v", err)
	}
}

func TestRepresentativeChangeIntentIsScopedAndStaleIntentsCannotSubmit(t *testing.T) {
	service, userID, nano := representativeChangeFixture(t)
	ctx := t.Context()
	template, err := service.PrepareRepresentativeChange(ctx, userID, claimAccount, claimAccount)
	if err != nil {
		t.Fatal(err)
	}
	signature, work := strings.Repeat("B", 128), "0000000000000000"
	if _, err := service.SubmitRepresentativeChange(ctx, userID, validTransferRecipient, template.ChangeID, signature, work); !errors.Is(err, ErrRepresentativeChangeIntentUnavailable) {
		t.Errorf("wrong account error = %v", err)
	}
	if _, err := service.SubmitRepresentativeChange(ctx, userID+1, claimAccount, template.ChangeID, signature, work); !errors.Is(err, ErrRepresentativeChangeIntentUnavailable) {
		t.Errorf("wrong user error = %v", err)
	}
	nano.info.Frontier = strings.Repeat("C", 64)
	if _, err := service.SubmitRepresentativeChange(ctx, userID, claimAccount, template.ChangeID, signature, work); !errors.Is(err, ErrRepresentativeChangeIntentUnavailable) {
		t.Errorf("stale frontier error = %v", err)
	}
	if nano.gotBlock.Account != "" {
		t.Error("stale representative change was submitted")
	}
}

func TestExpiredRepresentativeChangeIntentIsRemoved(t *testing.T) {
	service, userID, nano := representativeChangeFixture(t)
	ctx := t.Context()
	template, err := service.PrepareRepresentativeChange(ctx, userID, claimAccount, claimAccount)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.usersDatabase().ExecContext(ctx, `UPDATE representative_change_intents SET expires_at = 0 WHERE token_hash = ?`, hashTransferID(template.ChangeID))
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := result.RowsAffected(); err != nil || rows != 1 {
		t.Fatalf("backdated %d intents (%v), want one", rows, err)
	}
	if _, err := service.SubmitRepresentativeChange(ctx, userID, claimAccount, template.ChangeID, strings.Repeat("C", 128), "0000000000000000"); !errors.Is(err, ErrRepresentativeChangeIntentUnavailable) {
		t.Fatalf("expired submission error = %v", err)
	}
	if nano.gotBlock.Account != "" {
		t.Error("expired representative change was submitted")
	}
}
