package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"

	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

// rawUnitsPerWYRD is 10^30: the number of raw units in one WYRD. Amounts
// from the backend are exact raw-unit decimal strings; all formatting uses
// integer arithmetic on big.Int so precision is never lost (no floats).
var rawUnitsPerWYRD = new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)

// BalanceCommand implements the `/balance` command: query the invoking
// user's current WYRDCOIN balance. The reply is ephemeral, so only the
// requesting user sees their own balance.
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

// Execute handles one invocation by asking the backend for the invoking
// user's confirmed balance and replying ephemerally with the amounts.
func (c *BalanceCommand) Execute(ctx context.Context, inv Invocation) (Response, error) {
	c.log.Info("balance command invoked", "user_id", inv.UserID, "guild_id", inv.GuildID)

	balance, err := c.client.GetUserBalance(ctx, inv.UserID)
	if err != nil {
		if errors.Is(err, wyrdcoin.ErrUserNotFound) {
			return Response{
				Content:   "You don't have a WYRDCOIN account yet — enroll in the web wallet first, then check back!",
				Ephemeral: true,
			}, nil
		}
		c.log.Warn("balance lookup failed", "user_id", inv.UserID, "error", err)
		return Response{}, err
	}

	content, err := formatBalanceMessage(balance)
	if err != nil {
		c.log.Error("malformed balance response", "user_id", inv.UserID, "error", err)
		return Response{}, err
	}
	return Response{Content: content, Ephemeral: true}, nil
}

// formatBalanceMessage renders the balance snapshot for the reply.
func formatBalanceMessage(b wyrdcoin.UserBalance) (string, error) {
	balance, err := formatWYRD(b.Balance)
	if err != nil {
		return "", err
	}
	incoming, err := formatWYRD(b.Incoming)
	if err != nil {
		return "", err
	}
	total, err := formatWYRD(b.Total)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "💰 **Balance:** %s", balance)
	fmt.Fprintf(&sb, "\n📥 **Unclaimed incoming:** %s", incoming)
	fmt.Fprintf(&sb, "\n🏦 **Total:** %s", total)
	return sb.String(), nil
}

// formatWYRD converts a raw-unit decimal string to a WYRD amount with up to
// 30 decimal places, stripping trailing zeros. It uses big.Int only, so
// amounts larger than float64 precision stay exact.
func formatWYRD(raw string) (string, error) {
	value, ok := new(big.Int).SetString(raw, 10)
	if !ok || value.Sign() < 0 {
		return "", fmt.Errorf("invalid raw amount %q", raw)
	}
	whole := new(big.Int).Quo(value, rawUnitsPerWYRD)
	fraction := new(big.Int).Rem(value, rawUnitsPerWYRD).String()
	for len(fraction) < 30 {
		fraction = "0" + fraction
	}
	fraction = strings.TrimRight(fraction, "0")
	if fraction == "" {
		return whole.String() + " WYRD", nil
	}
	return whole.String() + "." + fraction + " WYRD", nil
}
