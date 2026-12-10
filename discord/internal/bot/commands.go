// Package bot implements the Discord bot skeleton: a minimal gateway
// client, an interaction dispatcher, and the command registry. Wallet
// features are not implemented yet.
package bot

import (
	"context"
	"fmt"
	"sort"
)

// Option is a slash-command option passed by the user. Values are kept as
// strings here; numeric options are converted by commands as needed.
type Option struct {
	Name  string
	Value string
}

// Invocation is the normalized user input a command receives.
type Invocation struct {
	// InteractionID, AppID, and Token identify the interaction for the
	// REST API when responding.
	InteractionID string
	AppID         string
	Token         string

	// UserID and UserName identify the invoking Discord user.
	UserID   string
	UserName string

	// GuildID is set for guild (server) invocations, empty for DMs.
	GuildID string

	// CommandName is the invoked slash command name.
	CommandName string

	// Options are the string-valued command options, in submission order.
	Options []Option
}

// Response is what a command replies with.
type Response struct {
	// Content is the reply message text.
	Content string
	// Ephemeral makes the reply visible only to the invoking user.
	Ephemeral bool
}

// Command is the extension point for bot features. Register a Command in
// the Registry to add a slash command; implement Execute to add behavior.
type Command interface {
	// Name is the slash command name (lowercase, no spaces).
	Name() string
	// Description is shown in the Discord command picker.
	Description() string
	// Execute handles one invocation. Returning an error makes the
	// dispatcher reply with a generic failure message.
	Execute(ctx context.Context, inv Invocation) (Response, error)
}

// DeferredExecution represents a command whose response needs to remain
// open while external work completes. Initial is shown privately after the
// interaction is deferred; Wait returns the final response and whether it
// should be posted publicly. Cancel releases any long-lived resources.
type DeferredExecution struct {
	Initial Response
	Wait    func(context.Context) (Response, bool, error)
	Cancel  func()
}

// DeferredCommand is used for interactions that may outlast Discord's
// initial-response deadline. The bot defers ephemerally before calling Begin.
type DeferredCommand interface {
	Begin(ctx context.Context, inv Invocation) (*DeferredExecution, error)
}

// Registry holds the bot's commands in registration order.
type Registry struct {
	commands map[string]Command
	names    []string
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{commands: make(map[string]Command)}
}

// Register adds a command. Later registrations of the same name replace
// earlier ones.
func (r *Registry) Register(cmd Command) {
	if cmd == nil || r == nil {
		return
	}
	name := cmd.Name()
	if _, exists := r.commands[name]; !exists {
		r.names = append(r.names, name)
	}
	r.commands[name] = cmd
}

// Get returns the command registered under name.
func (r *Registry) Get(name string) (Command, bool) {
	cmd, ok := r.commands[name]
	return cmd, ok
}

// Names returns registered command names in registration order.
func (r *Registry) Names() []string {
	names := make([]string, len(r.names))
	copy(names, r.names)
	sort.Strings(names)
	return names
}

// notImplementedMessage is the placeholder reply the skeleton commands
// return until their features are implemented.
func notImplementedMessage(name string) string {
	return fmt.Sprintf("`/%s` is not implemented yet — the WYRDCOIN bot is still in development. 🚧", name)
}
