package bot

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

type fakeCommand struct {
	name    string
	desc    string
	err     error
	calls   []Invocation
	content string
}

func (c *fakeCommand) Name() string        { return c.name }
func (c *fakeCommand) Description() string { return c.desc }
func (c *fakeCommand) Execute(_ context.Context, inv Invocation) (Response, error) {
	c.calls = append(c.calls, inv)
	if c.err != nil {
		return Response{}, c.err
	}
	return Response{Content: c.content, Ephemeral: true}, nil
}

func TestRegistryRegisterAndGet(t *testing.T) {
	r := NewRegistry()
	cmd := &fakeCommand{name: "ping", desc: "pong"}
	r.Register(cmd)

	got, ok := r.Get("ping")
	if !ok || got != Command(cmd) {
		t.Fatalf("Get(ping) = %v, %v; want registered command", got, ok)
	}
	if _, ok := r.Get("missing"); ok {
		t.Fatal("Get(missing) should not find a command")
	}
	names := r.Names()
	if len(names) != 1 || names[0] != "ping" {
		t.Fatalf("Names() = %v, want [ping]", names)
	}
}

func TestRegistryReplaceSameName(t *testing.T) {
	r := NewRegistry()
	first := &fakeCommand{name: "dup"}
	second := &fakeCommand{name: "dup"}
	r.Register(first)
	r.Register(second)

	got, _ := r.Get("dup")
	if got != Command(second) {
		t.Fatal("second registration should replace the first")
	}
	if len(r.Names()) != 1 {
		t.Fatalf("Names() = %v, want one entry", r.Names())
	}
}

func TestParseInteraction(t *testing.T) {
	payload := []byte(`{
		"id": "123",
		"application_id": "456",
		"token": "tok",
		"guild_id": "789",
		"user": {"id": "u1", "username": "weirdgirl"},
		"data": {
			"name": "send",
			"options": [
				{"name": "recipient", "type": 3, "value": "@someone"},
				{"name": "amount", "type": 10, "value": "1.5"},
				{"name": "note", "type": 3, "value": "for you"}
			]
		}
	}`)

	inv, err := parseInteraction(payload)
	if err != nil {
		t.Fatalf("parseInteraction: %v", err)
	}
	if inv.InteractionID != "123" || inv.AppID != "456" || inv.Token != "tok" {
		t.Errorf("interaction identity fields wrong: %+v", inv)
	}
	if inv.UserID != "u1" || inv.UserName != "weirdgirl" || inv.GuildID != "789" {
		t.Errorf("user fields wrong: %+v", inv)
	}
	if inv.CommandName != "send" {
		t.Errorf("CommandName = %q, want send", inv.CommandName)
	}
	// Only string options (type 3) are captured.
	if len(inv.Options) != 2 {
		t.Fatalf("Options = %v, want two string options", inv.Options)
	}
	if inv.Options[0].Name != "recipient" || inv.Options[0].Value != "@someone" {
		t.Errorf("first option wrong: %+v", inv.Options[0])
	}
	if inv.Options[1].Name != "note" || inv.Options[1].Value != "for you" {
		t.Errorf("second option wrong: %+v", inv.Options[1])
	}
}

func TestParseGuildInteractionUsesMemberUser(t *testing.T) {
	payload := []byte(`{
		"id":"123",
		"application_id":"456",
		"token":"tok",
		"guild_id":"789",
		"member":{"user":{"id":"guild-user","username":"guildname"}},
		"data":{"name":"balance"}
	}`)

	inv, err := parseInteraction(payload)
	if err != nil {
		t.Fatalf("parseInteraction: %v", err)
	}
	if inv.UserID != "guild-user" || inv.UserName != "guildname" {
		t.Errorf("guild member user fields = %q, %q; want guild-user, guildname", inv.UserID, inv.UserName)
	}
}

func TestParseInteractionInvalid(t *testing.T) {
	if _, err := parseInteraction([]byte("not json")); err == nil {
		t.Fatal("expected error for invalid payload")
	}
}

func TestHandleInteractionDispatchesToCommand(t *testing.T) {
	// The dispatcher path is exercised through handleInteraction using a
	// command that records its invocation; the REST response fails against
	// the unreachable test REST URL, which is logged and ignored.
	cmd := &fakeCommand{name: "ping", content: "pong"}
	b := &Bot{
		registry: NewRegistry(),
		log:      slog.New(slog.NewTextHandler(discard{}, nil)),
		rest:     newRESTClient("test-token"),
	}
	b.registry.Register(cmd)

	payload := []byte(`{"id":"1","application_id":"2","token":"3","user":{"id":"u"},"data":{"name":"ping"}}`)
	b.handleInteraction(payload)

	if len(cmd.calls) != 1 {
		t.Fatalf("command calls = %d, want 1", len(cmd.calls))
	}
	if cmd.calls[0].CommandName != "ping" || cmd.calls[0].UserID != "u" {
		t.Errorf("invocation wrong: %+v", cmd.calls[0])
	}
}

func TestHandleInteractionUnknownCommand(t *testing.T) {
	b := &Bot{
		registry: NewRegistry(),
		log:      slog.New(slog.NewTextHandler(discard{}, nil)),
		rest:     newRESTClient("test-token"),
	}
	payload := []byte(`{"id":"1","application_id":"2","token":"3","user":{"id":"u"},"data":{"name":"nope"}}`)
	b.handleInteraction(payload) // must not panic
}

func TestHandleInteractionCommandError(t *testing.T) {
	cmd := &fakeCommand{name: "boom", err: errors.New("boom")}
	b := &Bot{
		registry: NewRegistry(),
		log:      slog.New(slog.NewTextHandler(discard{}, nil)),
		rest:     newRESTClient("test-token"),
	}
	b.registry.Register(cmd)

	payload := []byte(`{"id":"1","application_id":"2","token":"3","user":{"id":"u"},"data":{"name":"boom"}}`)
	b.handleInteraction(payload) // must not panic; error is logged

	if len(cmd.calls) != 1 {
		t.Fatalf("command calls = %d, want 1", len(cmd.calls))
	}
}

func TestBalanceCommandStubClientError(t *testing.T) {
	cmd := NewBalanceCommand(wyrdcoin.NewStubClient(), slog.New(slog.NewTextHandler(discard{}, nil)))
	if cmd.Name() != "balance" || cmd.Description() == "" {
		t.Fatalf("balance command metadata wrong: %q / %q", cmd.Name(), cmd.Description())
	}
	// The stub client fails every call, so the command must surface the
	// error and let the dispatcher reply with a generic failure message.
	res, err := cmd.Execute(context.Background(), Invocation{UserID: "u"})
	if err == nil {
		t.Fatal("Execute with the stub client should return an error")
	}
	if res.Content != "" {
		t.Fatalf("reply = %q, want no content on error", res.Content)
	}
}

func TestSendCommandMetadataAndUsage(t *testing.T) {
	cmd := NewSendCommand(wyrdcoin.NewStubClient(), "http://localhost:8000", slog.New(slog.NewTextHandler(discard{}, nil)))
	if cmd.Name() != "send" || cmd.Description() == "" {
		t.Fatalf("send command metadata wrong: %q / %q", cmd.Name(), cmd.Description())
	}
	// Missing options reply with the usage message and never call the
	// backend, so the stub client's errors cannot surface here.
	res, err := cmd.Execute(context.Background(), Invocation{UserID: "u"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "Usage: `/send <recipient> <amount>`") {
		t.Fatalf("reply = %+v, want an ephemeral usage message", res)
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
