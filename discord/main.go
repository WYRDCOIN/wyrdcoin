// Command discord runs the WYRDCOIN Discord bot.
//
// The bot is currently a skeleton: it connects to the Discord gateway,
// registers slash commands, and dispatches interactions, but the wallet
// features behind /balance and /send are not implemented yet. See
// internal/wyrdcoin for the backend client interface the future
// implementations will use.
package main

import (
	"context"
	"errors"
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

	// TODO(features): replace the stub with an authenticated HTTP client
	// once the balance and send features are implemented. The stub makes
	// every wallet call fail with ErrNotImplemented so the commands can
	// respond politely instead of crashing.
	api := wyrdcoin.NewStubClient()
	if api == nil {
		return errors.New("wyrdcoin API client is unavailable")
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
