// Package wyrdcoin defines the interface the Discord bot uses to talk to
// the WYRDCOIN backend. HTTPClient is the production implementation;
// NewStubClient returns a client whose methods all fail with
// ErrNotImplemented for tests and skeleton use.
package wyrdcoin

import (
	"context"
	"errors"
)

// ErrNotImplemented is returned by stub API calls; the stub stands in for
// the backend in tests and skeleton runs.
var ErrNotImplemented = errors.New("wyrdcoin API integration is not implemented yet")

// ErrUserNotFound is returned when the Discord user is not registered or
// has no WYRDCOIN account assigned yet.
var ErrUserNotFound = errors.New("wyrdcoin user or account not found")

// Account is a WYRDCOIN account the bot can act on for a Discord user.
type Account struct {
	// ID is the public account address (wyrd_...).
	ID string
}

// UserBalance holds the confirmed amounts of a registered Discord user's
// account in raw units as decimal strings, matching the backend API's
// convention of never exposing amounts as floating point numbers. See
// backend/docs/api.md.
type UserBalance struct {
	// AccountID is the public account address (wyrd_...).
	AccountID string
	// Balance is the confirmed spendable amount.
	Balance string
	// Incoming is the confirmed unclaimed incoming amount.
	Incoming string
	// Total is balance + incoming.
	Total string
}

// Client is the backend surface the bot needs. Implementations must be
// safe for concurrent use.
//
// Balances are public ledger data (see docs/BALANCE_PRIVACY.md), so the
// balance endpoints need no bot authentication. The send flow likewise
// needs no private backend access: the bot only resolves recipient Discord
// IDs to public account addresses and hands the user a web wallet
// confirmation link, so it never prepares or signs transfers server-side.
type Client interface {
	// ResolveAccount maps a Discord user ID to their registered WYRDCOIN
	// account. Returns ErrUserNotFound if the user has not registered a
	// wallet.
	ResolveAccount(ctx context.Context, discordUserID string) (Account, error)

	// GetUserBalance returns the current confirmed balance of the
	// invoking Discord user's account. Returns ErrUserNotFound if the
	// user has not registered a wallet.
	GetUserBalance(ctx context.Context, discordUserID string) (UserBalance, error)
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

// GetUserBalance always returns ErrNotImplemented.
func (*StubClient) GetUserBalance(context.Context, string) (UserBalance, error) {
	return UserBalance{}, ErrNotImplemented
}
