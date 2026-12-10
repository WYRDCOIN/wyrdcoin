package bot

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/gorilla/websocket"

	"github.com/wyrdcoin/discord/internal/config"
	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

// Bot connects to Discord and dispatches interactions to registered
// commands. It is the skeleton's composition root for the gateway side.
type Bot struct {
	cfg      config.Config
	api      wyrdcoin.Client
	registry *Registry
	log      *slog.Logger
	rest     *restClient
}

// New builds a Bot. The api client is held for future command
// implementations; the skeleton itself only dispatches.
func New(cfg config.Config, api wyrdcoin.Client, registry *Registry, log *slog.Logger) *Bot {
	if log == nil {
		log = slog.Default()
	}
	if registry == nil {
		registry = NewRegistry()
	}
	return &Bot{
		cfg:      cfg,
		api:      api,
		registry: registry,
		log:      log,
		rest:     newRESTClient(cfg.BotToken),
	}
}

// Run connects to the Discord gateway and serves interactions until ctx
// is cancelled.
func (b *Bot) Run(ctx context.Context) error {
	gwURL, err := b.rest.fetchGatewayURL(ctx)
	if err != nil {
		return fmt.Errorf("fetch gateway url: %w", err)
	}

	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, gwURL, nil)
	if err != nil {
		if resp != nil {
			return fmt.Errorf("dial gateway %s: %w (status %d)", gwURL, err, resp.StatusCode)
		}
		return fmt.Errorf("dial gateway %s: %w", gwURL, err)
	}
	defer conn.Close()
	conn.SetReadLimit(1 << 20)

	g := &gateway{conn: conn, log: b.log}
	return g.run(ctx, b.cfg.BotToken, b.onEvent)
}

// onEvent handles gateway DISPATCH events. Only interactions are acted on
// in the skeleton; dispatch events are ACKed by the gateway itself.
func (b *Bot) onEvent(ev event) error {
	switch ev.T {
	case "INTERACTION_CREATE":
		b.handleInteraction(ev.D)
	case "READY":
		b.log.Info("connected to discord gateway")
	default:
		b.log.Debug("gateway event", "type", ev.T)
	}
	return nil
}

// handleInteraction parses and dispatches one interaction, replying with
// the command's response or a generic failure message.
func (b *Bot) handleInteraction(payload []byte) {
	inv, err := parseInteraction(payload)
	if err != nil {
		b.log.Warn("failed to parse interaction", "error", err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd, ok := b.registry.Get(inv.CommandName)
	if !ok {
		b.log.Info("unknown command invoked", "command", inv.CommandName)
		return
	}

	res, err := cmd.Execute(ctx, inv)
	if err != nil {
		b.log.Error("command failed", "command", inv.CommandName, "error", err)
		res = Response{
			Content:   "Something went wrong. Please try again later.",
			Ephemeral: true,
		}
	}

	if err := b.rest.respondToInteraction(ctx, inv, res); err != nil {
		b.log.Error("failed to respond to interaction",
			"command", inv.CommandName, "error", err)
	}
}
