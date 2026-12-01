package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/blockchain"
)

const (
	claimAccount   = "nano_3xkm8hx881xpnayyzoyy7dwcnjiwp35wshrktmpx79qmp9otew5d3trwtsbs"
	claimPublicKey = "F65333FA6303B6A23DEFD7DE2AF8AA461CB047CCBF12D4EDD29EF3B1EBA6706B"
)

type claimLedgerFixture struct {
	*transferNanoFixture
	amount, account, reference string
	err                        error
}

func (f *claimLedgerFixture) GetClaimableAmount(_ context.Context, account, reference string) (string, error) {
	f.account, f.reference = account, reference
	return f.amount, f.err
}

func TestPrepareClaim(t *testing.T) {
	ctx := t.Context()
	service, user, nano, store := newTransferServiceFixture(t)
	database := service.usersDatabase()
	if _, err := database.ExecContext(ctx, `UPDATE users SET nano_account = ? WHERE id = ?`, claimAccount, user.ID); err != nil {
		t.Fatal(err)
	}
	ledger := &claimLedgerFixture{transferNanoFixture: nano}
	service.blockchain = ledger
	frontier := "1350139FD4B4029BFC2142A542F02477D022B0AC615DBF6BF0486BD8A49E2EA4"
	nano.info = &blockchain.AccountInfo{Frontier: frontier, Balance: "40", RepresentativeBlock: validTransferRecipient}
	for _, tt := range []struct {
		name, amount, previous, rep, root, next string
		accountErr                              error
	}{
		{"first claim", "40", zeroPrevious, claimAccount, claimPublicKey, "40", &blockchain.RPCError{Message: "Account not found"}},
		{"subsequent claim", "9007199254740993", frontier, validTransferRecipient, frontier, "9007199254741033", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			nano.infoErr, ledger.amount = tt.accountErr, tt.amount
			reference := strings.Repeat("ab", 32)
			prepared, err := service.PrepareClaim(ctx, user.ID, claimAccount, reference)
			if err != nil {
				t.Fatal(err)
			}
			want := blockchain.Block{Type: "state", Subtype: "receive", Account: claimAccount, Previous: tt.previous,
				Representative: tt.rep, Balance: tt.next, Link: strings.ToUpper(reference)}
			if prepared.Block != want || prepared.Previous != tt.previous || prepared.Representative != tt.rep ||
				prepared.WorkRoot != tt.root || prepared.Amount != tt.amount || prepared.WorkThreshold != "ffc0000000000000" {
				t.Fatalf("template = %+v, want block %+v", prepared, want)
			}
			if ledger.account != claimAccount || ledger.reference != want.Link || nano.gotWorkRoot != "" || nano.gotBlock.Account != "" || len(store.transactions) != 0 {
				t.Fatal("unexpected node or transaction store activity")
			}
			var expiry int64
			if err := database.QueryRowContext(ctx, `SELECT expires_at FROM claim_intents WHERE token_hash = ? AND user_id = ? AND account = ? AND source_reference = ? AND amount = ? AND block_json = ?`,
				hashTransferID(prepared.ClaimID), user.ID, claimAccount, want.Link, tt.amount, marshalTransferBlock(want)).Scan(&expiry); err != nil {
				t.Fatal(err)
			}
			if expiry != prepared.ExpiresAt.UnixMilli() || time.Until(prepared.ExpiresAt) <= 0 || time.Until(prepared.ExpiresAt) > defaultTransferIntentTTL {
				t.Fatalf("unexpected expiry %v", prepared.ExpiresAt)
			}
		})
	}
	if _, err := service.PrepareClaim(ctx, user.ID, validTransferRecipient, strings.Repeat("A", 64)); !errors.Is(err, ErrClaimAccountNotOwned) {
		t.Fatalf("unowned account returned %v", err)
	}
	if _, err := service.PrepareClaim(ctx, user.ID, claimAccount, "not a hash"); !errors.Is(err, ErrInvalidClaimSource) {
		t.Fatalf("malformed reference returned %v", err)
	}
	ledger.err = blockchain.ErrIncomingUnavailable
	if _, err := service.PrepareClaim(ctx, user.ID, claimAccount, strings.Repeat("A", 64)); !errors.Is(err, blockchain.ErrIncomingUnavailable) {
		t.Fatalf("unavailable source returned %v", err)
	}
}
