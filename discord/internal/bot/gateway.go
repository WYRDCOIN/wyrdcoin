package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Discord gateway opcodes used by the bot.
const (
	opDispatch  int = 0
	opHeartbeat int = 1
	opIdentify  int = 2
	opResume    int = 6
	opReconnect int = 7
	opHello     int = 10
)

// Heartbeat defaults; the server-suggested interval from HELLO takes
// precedence when provided.
const defaultHeartbeatInterval = 45 * time.Second

// event is a decoded gateway payload. Unknown fields are ignored so the
// skeleton keeps working as Discord adds events.
type event struct {
	Op int             `json:"op"`
	T  string          `json:"t"`
	S  *int            `json:"s"`
	D  json.RawMessage `json:"d"`
}

// interactionData is the payload of INTERACTION_CREATE.
type interactionData struct {
	Name string `json:"name"`
	// Options are slash-command options; the skeleton only handles string
	// options (type 3).
	Options []struct {
		Name  string          `json:"name"`
		Type  int             `json:"type"`
		Value json.RawMessage `json:"value"`
	} `json:"options"`
}

// interaction is the subset of an INTERACTION_CREATE event the bot needs.
type interaction struct {
	ID            string             `json:"id"`
	ApplicationID string             `json:"application_id"`
	Token         string             `json:"token"`
	User          *interactionUser   `json:"user"`
	Member        *interactionMember `json:"member"`
	GuildID       string             `json:"guild_id"`
	Data          interactionData    `json:"data"`
}

type interactionUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type interactionMember struct {
	User *interactionUser `json:"user"`
}

// parseInteraction decodes an INTERACTION_CREATE payload. It is a function
// value so tests can exercise parsing without a gateway connection.
func parseInteraction(payload []byte) (Invocation, error) {
	var in interaction
	if err := json.Unmarshal(payload, &in); err != nil {
		return Invocation{}, fmt.Errorf("decode interaction: %w", err)
	}

	inv := Invocation{
		InteractionID: in.ID,
		AppID:         in.ApplicationID,
		Token:         in.Token,
		GuildID:       in.GuildID,
		CommandName:   in.Data.Name,
	}
	user := in.User
	if user == nil && in.Member != nil {
		user = in.Member.User
	}
	if user != nil {
		inv.UserID = user.ID
		inv.UserName = user.Username
	}
	for _, opt := range in.Data.Options {
		if opt.Type != 3 { // 3 = STRING
			continue
		}
		var v string
		if err := json.Unmarshal(opt.Value, &v); err != nil {
			continue
		}
		inv.Options = append(inv.Options, Option{Name: opt.Name, Value: v})
	}
	return inv, nil
}

// gateway is a minimal Discord gateway connection: identify, heartbeat,
// and dispatch events to a handler. Reconnects by re-identifying (resume
// is intentionally not implemented in the skeleton).
type gateway struct {
	conn              *websocket.Conn
	log               *slog.Logger
	mu                sync.Mutex
	seq               *int
	heartbeatInterval time.Duration
}

func (g *gateway) send(op int, v any) error {
	payload, err := json.Marshal(map[string]any{"op": op, "d": v})
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.conn.WriteMessage(websocket.TextMessage, payload)
}

func (g *gateway) identify(token string) error {
	return g.send(opIdentify, map[string]any{
		"token":   token,
		"intents": 1, // GUILDS is required for guild slash-command interactions; no privileged intents are needed.
		"properties": map[string]string{
			"os":      "linux",
			"browser": "wyrdcoin-discord-bot",
			"device":  "wyrdcoin-discord-bot",
		},
	})
}

// run reads gateway events until ctx is cancelled or the connection dies.
// Events are passed to onEvent, which handles acks and dispatch internally.
func (g *gateway) run(ctx context.Context, token string, onEvent func(ev event) error) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		var ev event
		if err := g.conn.ReadJSON(&ev); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			g.log.Warn("gateway read failed, reconnecting", "error", err)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
			}
			if err := g.reconnect(ctx, token); err != nil {
				g.log.Warn("gateway reconnect failed", "error", err)
				continue
			}
			continue
		}

		if err := g.handleEvent(ctx, token, ev, onEvent); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			g.log.Warn("gateway event handling failed, reconnecting", "error", err)
			if err := g.reconnect(ctx, token); err != nil {
				g.log.Warn("gateway reconnect failed", "error", err)
			}
		}
	}
}

func (g *gateway) handleEvent(ctx context.Context, token string, ev event, onEvent func(event) error) error {
	switch ev.Op {
	case opHello:
		var hello struct {
			HeartbeatInterval float64 `json:"heartbeat_interval"`
		}
		if err := json.Unmarshal(ev.D, &hello); err == nil && hello.HeartbeatInterval > 0 {
			g.heartbeatInterval = time.Duration(hello.HeartbeatInterval) * time.Millisecond
		}
		if err := g.identify(token); err != nil {
			return fmt.Errorf("identify: %w", err)
		}
		return g.startHeartbeat(ctx)
	case opDispatch:
		if ev.S != nil {
			g.mu.Lock()
			g.seq = ev.S
			g.mu.Unlock()
		}
		return onEvent(ev)
	case opReconnect:
		return fmt.Errorf("server requested reconnect")
	default:
		g.log.Debug("unhandled gateway opcode", "op", ev.Op)
		return nil
	}
}

// startHeartbeat sends heartbeats on a fixed interval until ctx is done.
// A heartbeat failure is logged; the read loop handles reconnection.
func (g *gateway) startHeartbeat(ctx context.Context) error {
	interval := g.heartbeatInterval
	if interval <= 0 {
		interval = defaultHeartbeatInterval
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				g.mu.Lock()
				seq := g.seq
				g.mu.Unlock()
				if err := g.send(opHeartbeat, seq); err != nil {
					g.log.Warn("heartbeat failed", "error", err)
					return
				}
			}
		}
	}()
	return nil
}

func (g *gateway) reconnect(ctx context.Context, token string) error {
	g.mu.Lock()
	seq := g.seq
	g.mu.Unlock()

	d := map[string]any{"token": token}
	if seq != nil {
		d["seq"] = *seq
		// Resume if the server supports it; fall back to identify.
		if err := g.send(opResume, d); err == nil {
			return nil
		}
	}
	return g.identify(token)
}
