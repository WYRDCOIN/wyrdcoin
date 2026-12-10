// Command discord runs the WYRDCOIN Discord bot.
//
// The bot connects to the Discord gateway, registers slash commands, and
// dispatches interactions. /balance queries the invoking user's public
// ledger balance via the backend; /send is still a skeleton pending the
// web-wallet confirmation flow (see docs/TASKS.md).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/wyrdcoin/discord/internal/bot"
	"github.com/wyrdcoin/discord/internal/config"
	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "discord bot: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	// The HTTP client talks to the public balance endpoints; balances are
	// public ledger data (docs/BALANCE_PRIVACY.md) so no bot secret is
	// needed yet. The send flow's CreateSendIntent still reports
	// ErrNotImplemented until that feature lands.
	api, err := wyrdcoin.NewHTTPClient(cfg.APIBaseURL, nil)
	if err != nil {
		return fmt.Errorf("wyrdcoin API client: %w", err)
	}

	registry := bot.NewRegistry()
	registry.Register(bot.NewBalanceCommand(api, logger))
	registry.Register(bot.NewSendCommand(api, logger))

	b := bot.New(cfg, api, registry, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("starting discord bot", "commands", registry.Names())
	return b.Run(ctx)
}
