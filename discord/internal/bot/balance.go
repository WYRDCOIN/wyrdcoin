package bot

import (
	"context"
	"log/slog"

	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

// BalanceCommand implements the `/balance` command: query the invoking
// user's current WYRDCOIN balance. The feature is a skeleton; the flow it
// will implement is outlined below.
type BalanceCommand struct {
	client wyrdcoin.Client
	log    *slog.Logger
}

// NewBalanceCommand registers the `/balance` command against a backend client.
func NewBalanceCommand(client wyrdcoin.Client, log *slog.Logger) *BalanceCommand {
	if log == nil {
		log = slog.Default()
	}
	return &BalanceCommand{client: client, log: log}
}

// Name implements Command.
func (*BalanceCommand) Name() string { return "balance" }

// Description implements Command.
func (*BalanceCommand) Description() string { return "Check your WYRD balance" }

// Execute handles one invocation.
//
// TODO(features): implement the query flow:
//  1. client.ResolveAccount(inv.UserID) — map the Discord user to their
//     WYRDCOIN account (the backend authenticates the bot with the shared
//     secret so it can answer balance queries on the user's behalf).
//  2. client.GetBalance(account.ID) — fetch balance/incoming/total.
//  3. Format raw-unit decimal strings for display (never float) and reply.
//
// Until then it replies with a placeholder and logs that the feature is
// pending.
func (c *BalanceCommand) Execute(ctx context.Context, inv Invocation) (Response, error) {
	c.log.Info("balance command invoked", "user_id", inv.UserID, "guild_id", inv.GuildID)

	if _, err := c.client.ResolveAccount(ctx, inv.UserID); err != nil {
		return Response{Content: notImplementedMessage(c.Name()), Ephemeral: true}, nil
	}

	// Unreachable with the stub client today; kept as the extension point.
	return Response{Content: notImplementedMessage(c.Name()), Ephemeral: true}, nil
}
