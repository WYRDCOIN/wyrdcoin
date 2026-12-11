// Package config loads bot configuration from environment variables.
package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// Config holds the bot's runtime configuration.
type Config struct {
	// BotToken is the Discord bot token used for the gateway and REST API.
	BotToken string

	// GuildID optionally limits command registration to one guild for
	// immediate development/testing updates. Empty registers global commands.
	GuildID string

	// APIBaseURL is the base URL of the WYRDCOIN backend the bot queries
	// for balances and send intents. It defaults to the local backend.
	APIBaseURL string

	// BotSharedSecret is reserved for authenticating the bot to the backend
	// for trusted queries. All current features (balances and the send
	// confirmation flow) use public endpoints, so nothing uses it yet; see
	// docs/BALANCE_PRIVACY.md. Empty means unset.
	BotSharedSecret string

	// WebWalletURL is the base URL of the WYRD web wallet dashboard that
	// `/send` confirmation links point at (for example
	// http://localhost:8000). The bot only ever hands users a link; the
	// wallet itself confirms and signs the send. Empty means unset, in
	// which case `/send` explains that the bot is not configured.
	WebWalletURL string
}

// Default values used when the environment does not override them.
const (
	defaultAPIBaseURL = "http://127.0.0.1:8080"
)

// Environment variable names.
const (
	EnvBotToken        = "DISCORD_BOT_TOKEN"
	EnvGuildID         = "DISCORD_GUILD_ID"
	EnvAPIBaseURL      = "WYRDCOIN_API_URL"
	EnvBotSharedSecret = "WYRDCOIN_BOT_SHARED_SECRET"
	EnvWebWalletURL    = "WYRDCOIN_WEB_WALLET_URL"
	EnvFile            = "APP_ENV_FILE"
)

// Load reads configuration from the environment, optionally loading an .env
// file first. Process environment variables take precedence over the file,
// matching the backend's configuration behavior.
func Load() (Config, error) {
	if envFile := os.Getenv(EnvFile); envFile != "" {
		if err := godotenv.Load(envFile); err != nil && !os.IsNotExist(err) {
			return Config{}, fmt.Errorf("load env file %q: %w", envFile, err)
		}
	} else {
		// Best-effort load of a local .env; missing file is not an error.
		if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
			return Config{}, fmt.Errorf("load .env: %w", err)
		}
	}

	cfg := Config{
		BotToken:        os.Getenv(EnvBotToken),
		GuildID:         strings.TrimSpace(os.Getenv(EnvGuildID)),
		APIBaseURL:      envOr(EnvAPIBaseURL, defaultAPIBaseURL),
		BotSharedSecret: os.Getenv(EnvBotSharedSecret),
		WebWalletURL:    strings.TrimSpace(os.Getenv(EnvWebWalletURL)),
	}

	if cfg.BotToken == "" {
		return Config{}, fmt.Errorf("%s is required (create a bot in the Discord Developer Portal)", EnvBotToken)
	}
	if cfg.APIBaseURL == "" {
		return Config{}, fmt.Errorf("%s must not be empty", EnvAPIBaseURL)
	}
	return cfg, nil
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
