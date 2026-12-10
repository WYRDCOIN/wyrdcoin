// Package config loads bot configuration from environment variables.
package config

import (
	"fmt"
	"os"

	"github.com/joho/godotenv"
)

// Config holds the bot's runtime configuration.
type Config struct {
	// BotToken is the Discord bot token used for the gateway and REST API.
	BotToken string

	// APIBaseURL is the base URL of the WYRDCOIN backend the bot queries
	// for balances and send intents. It defaults to the local backend.
	APIBaseURL string

	// BotSharedSecret is reserved for authenticating the bot to the backend
	// for trusted queries (for example the upcoming send flow). Balances are
	// public ledger data served by public endpoints, so the balance feature
	// does not use it (see docs/BALANCE_PRIVACY.md). Empty means unset.
	BotSharedSecret string
}

// Default values used when the environment does not override them.
const (
	defaultAPIBaseURL = "http://127.0.0.1:8080"
)

// Environment variable names.
const (
	EnvBotToken        = "DISCORD_BOT_TOKEN"
	EnvAPIBaseURL      = "WYRDCOIN_API_URL"
	EnvBotSharedSecret = "WYRDCOIN_BOT_SHARED_SECRET"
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
		APIBaseURL:      envOr(EnvAPIBaseURL, defaultAPIBaseURL),
		BotSharedSecret: os.Getenv(EnvBotSharedSecret),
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
