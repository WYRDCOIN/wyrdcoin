package bot

import (
	"context"
	"log/slog"

	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

// SendCommand implements the `/send` command: send WYRD to another user.
// The feature is a skeleton; the flow it will implement is outlined below.
type SendCommand struct {
	client wyrdcoin.Client
	log    *slog.Logger
}

// NewSendCommand registers the `/send` command against a backend client.
func NewSendCommand(client wyrdcoin.Client, log *slog.Logger) *SendCommand {
	if log == nil {
		log = slog.Default()
	}
	return &SendCommand{client: client, log: log}
}

// Name implements Command.
func (*SendCommand) Name() string { return "send" }

// Description implements Command.
func (*SendCommand) Description() string { return "Send WYRD to another user" }

// Execute handles one invocation.
//
// TODO(features): implement the send flow:
//  1. Parse recipient (WYRDCOIN account address or Discord handle) and
//     amount from inv.Options ("recipient", "amount", optional "note").
//  2. client.CreateSendIntent(inv.UserID, req) — prepare the transfer and
//     get a web wallet confirmation URL.
//  3. Reply ephemerally with the confirmation link so the user completes
//     the transaction in the web wallet (the bot never signs blocks).
//
// Until then it replies with a placeholder and logs that the feature is
// pending.
func (c *SendCommand) Execute(ctx context.Context, inv Invocation) (Response, error) {
	c.log.Info("send command invoked",
		"user_id", inv.UserID,
		"guild_id", inv.GuildID,
		"options", len(inv.Options))

	return Response{Content: notImplementedMessage(c.Name()), Ephemeral: true}, nil
}
