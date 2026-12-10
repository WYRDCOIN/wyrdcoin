// Package wyrdcoin defines the interface the Discord bot uses to talk to
// the WYRDCOIN backend. Concrete HTTP implementations are intentionally not
// implemented yet; NewStubClient returns a client whose methods all fail
// with ErrNotImplemented.
package wyrdcoin

import (
	"context"
	"errors"
)

// ErrNotImplemented is returned by stub API calls until the wallet
// features are implemented.
var ErrNotImplemented = errors.New("wyrdcoin API integration is not implemented yet")

// Account is a WYRDCOIN account the bot can act on for a Discord user.
type Account struct {
	// ID is the public account address (wyrd_...).
	ID string
}

// Balance holds raw-unit amounts as decimal strings, matching the backend
// API's convention of never exposing amounts as floating point numbers.
// See backend/docs/api.md.
type Balance struct {
	Balance  string // confirmed spendable amount
	Incoming string // confirmed unclaimed incoming amount
	Total    string // balance + incoming
}

// SendRequest describes a send the user asked the bot to start.
type SendRequest struct {
	// Recipient is a WYRDCOIN account address or a Discord handle; the
	// backend resolves handles to accounts.
	Recipient string
	// Amount is in raw units as a decimal string.
	Amount string
	// Note is an optional human-readable memo.
	Note string
}

// SendIntent is the backend's prepared-but-unconfirmed transaction. The
// bot's send flow hands the user the confirmation URL so the transaction
// is completed in the web wallet.
type SendIntent struct {
	// ID is the opaque transfer intent identifier.
	ID string
	// ConfirmURL is the web wallet URL the user opens to confirm.
	ConfirmURL string
}

// Client is the backend surface the bot needs. Implementations must be
// safe for concurrent use.
//
// Trusted queries: balances are not exposed by the backend's public API for
// accounts the caller does not own, so production implementations must
// authenticate the bot with the shared secret from
// config.Config.BotSharedSecret (recommended header: X-Wyrd-Bot-Auth).
type Client interface {
	// ResolveAccount maps a Discord user ID to their registered WYRDCOIN
	// account. Returns an error if the user has not registered a wallet.
	ResolveAccount(ctx context.Context, discordUserID string) (Account, error)

	// GetBalance returns the current balance of an account.
	GetBalance(ctx context.Context, accountID string) (Balance, error)

	// CreateSendIntent prepares a send on the user's behalf and returns a
	// confirmation link for the web wallet. The transaction is only
	// completed when the user confirms it in the web wallet.
	CreateSendIntent(ctx context.Context, discordUserID string, req SendRequest) (SendIntent, error)
}

// StubClient is a Client whose methods all fail with ErrNotImplemented. It
// lets the skeleton compile, run, and register its commands before the
// wallet features exist.
type StubClient struct{}

// NewStubClient returns a stub backend client.
func NewStubClient() *StubClient { return &StubClient{} }

// ResolveAccount always returns ErrNotImplemented.
func (*StubClient) ResolveAccount(context.Context, string) (Account, error) {
	return Account{}, ErrNotImplemented
}

// GetBalance always returns ErrNotImplemented.
func (*StubClient) GetBalance(context.Context, string) (Balance, error) {
	return Balance{}, ErrNotImplemented
}

// CreateSendIntent always returns ErrNotImplemented.
func (*StubClient) CreateSendIntent(context.Context, string, SendRequest) (SendIntent, error) {
	return SendIntent{}, ErrNotImplemented
}
