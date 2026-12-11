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

// reconnectBackoff is the delay between gateway connection attempts after
// the connection dies.
const reconnectBackoff = 5 * time.Second

// Run connects to the Discord gateway and serves interactions until ctx
// is cancelled. It re-dials the gateway whenever a connection ends so a
// dropped connection never leaves the bot deaf to interactions.
func (b *Bot) Run(ctx context.Context) error {
	applicationID, err := b.rest.fetchApplicationID(ctx)
	if err != nil {
		return fmt.Errorf("fetch Discord application ID: %w", err)
	}
	definitions, err := b.registry.applicationCommandDefinitions()
	if err != nil {
		return fmt.Errorf("build application command definitions: %w", err)
	}
	if err := b.rest.registerCommands(ctx, applicationID, b.cfg.GuildID, definitions); err != nil {
		return fmt.Errorf("register Discord application commands: %w", err)
	}
	if b.cfg.GuildID != "" {
		b.log.Info("registered Discord application commands", "scope", "guild", "guild_id", b.cfg.GuildID, "commands", len(definitions))
	} else {
		b.log.Info("registered Discord application commands", "scope", "global", "commands", len(definitions))
	}

	gwURL, err := b.rest.fetchGatewayURL(ctx)
	if err != nil {
		return fmt.Errorf("fetch gateway url: %w", err)
	}

	// The gateway connection is not durable: Discord drops it periodically
	// and network failures kill it at any time. Dial a fresh connection and
	// re-identify on every failure; the old connection is never reused.
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := b.runGatewayConnection(ctx, gwURL)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			b.log.Warn("discord gateway connection failed, retrying", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(reconnectBackoff):
		}
	}
}

// runGatewayConnection dials one gateway connection, identifies, and serves
// events until the connection dies or ctx is cancelled. It returns an error
// when the connection ends so the caller can retry with a fresh dial.
func (b *Bot) runGatewayConnection(ctx context.Context, gwURL string) error {
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, gwURL, nil)
	if err != nil {
		if resp != nil {
			return fmt.Errorf("dial gateway %s: %w (status %d)", gwURL, err, resp.StatusCode)
		}
		return fmt.Errorf("dial gateway %s: %w", gwURL, err)
	}
	defer conn.Close()
	// Close the WebSocket when the run context is canceled so the blocking
	// gateway read unblocks and the bot can shut down with the dev supervisor.
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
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

	cmd, ok := b.registry.Get(inv.CommandName)
	if !ok {
		b.log.Info("unknown command invoked", "command", inv.CommandName)
		return
	}

	if deferred, ok := cmd.(DeferredCommand); ok {
		ackCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := b.rest.deferInteraction(ackCtx, inv)
		cancel()
		if err != nil {
			b.log.Error("failed to defer interaction", "command", inv.CommandName, "error", err)
			return
		}
		go b.runDeferredInteraction(inv, deferred)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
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

func (b *Bot) runDeferredInteraction(inv Invocation, cmd DeferredCommand) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	execution, err := cmd.Begin(ctx, inv)
	if err != nil {
		b.log.Error("deferred command start failed", "command", inv.CommandName, "error", err)
		_ = b.rest.editOriginal(ctx, inv, Response{Content: "Something went wrong. Please try again later.", Ephemeral: true})
		return
	}
	if execution == nil {
		_ = b.rest.editOriginal(ctx, inv, Response{Content: "Something went wrong. Please try again later.", Ephemeral: true})
		return
	}
	if execution.Cancel != nil {
		defer execution.Cancel()
	}
	if err := b.rest.editOriginal(ctx, inv, execution.Initial); err != nil {
		b.log.Error("failed to publish deferred command response", "command", inv.CommandName, "error", err)
		return
	}
	if execution.Wait == nil {
		return
	}
	final, public, err := execution.Wait(ctx)
	if err != nil {
		b.log.Error("deferred command failed", "command", inv.CommandName, "error", err)
		final = Response{Content: "The send status could not be confirmed. Please check your wallet before retrying.", Ephemeral: true}
		public = false
	}
	if public {
		if err := b.rest.createFollowup(ctx, inv, final); err != nil {
			b.log.Error("failed to post public send follow-up", "error", err)
			_ = b.rest.editOriginal(ctx, inv, Response{Content: "The send was submitted, but Discord could not post the public notification. Check your wallet for the result.", Ephemeral: true})
			return
		}
		if err := b.rest.deleteOriginal(ctx, inv); err != nil {
			b.log.Warn("failed to remove deferred private response after public follow-up", "error", err)
		}
		return
	}
	if err := b.rest.editOriginal(ctx, inv, final); err != nil {
		b.log.Error("failed to update deferred private response", "error", err)
	}
}
