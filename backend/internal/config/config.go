package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/wrydcoin/backend/internal/logging"
)

// Config holds all configuration values
type Config struct {
	Server   ServerConfig
	Database DatabaseConfig
	Nano     NanoConfig
	Discord  DiscordConfig
	LogLevel string
}

// ServerConfig holds server settings
type ServerConfig struct {
	Addr string
	Port int
}

// DatabaseConfig holds database settings
type DatabaseConfig struct {
	DSN string
}

// NanoConfig holds Nano blockchain settings
type NanoConfig struct {
	RPCEndpoint string
}

// DiscordConfig holds Discord OAuth settings
type DiscordConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

// Load loads configuration from environment variables
func Load() (*Config, error) {
	cfg := &Config{
		Server: ServerConfig{
			Addr: "localhost",
			Port: 8080,
		},
		Database: DatabaseConfig{
			DSN: "wyrdcoin.db",
		},
		Nano: NanoConfig{
			RPCEndpoint: "http://localhost:8080",
		},
		Discord: DiscordConfig{
			ClientID:     "your-client-id",
			ClientSecret: "your-client-secret",
			RedirectURL:  "http://localhost:8080/auth/callback",
		},
		LogLevel: logging.InfoLevel,
	}

	// Load from environment variables
	if addr := os.Getenv("SERVER_ADDR"); addr != "" {
		cfg.Server.Addr = addr
	}

	if port := os.Getenv("SERVER_PORT"); port != "" {
		if parsedPort, err := strconv.Atoi(port); err == nil {
			cfg.Server.Port = parsedPort
		} else {
			cfg.Server.Port = 8080 // default
		}
	}

	if dsn := os.Getenv("DATABASE_DSN"); dsn != "" {
		cfg.Database.DSN = dsn
	}

	if rpc := os.Getenv("NANO_RPC_URL"); rpc != "" {
		cfg.Nano.RPCEndpoint = rpc
	}

	if clientId := os.Getenv("DISCORD_CLIENT_ID"); clientId != "" {
		cfg.Discord.ClientID = clientId
	}

	if clientSecret := os.Getenv("DISCORD_CLIENT_SECRET"); clientSecret != "" {
		cfg.Discord.ClientSecret = clientSecret
	}

	if redirectURL := os.Getenv("DISCORD_REDIRECT_URL"); redirectURL != "" {
		cfg.Discord.RedirectURL = redirectURL
	}

	if logLevel := os.Getenv("LOG_LEVEL"); logLevel != "" {
		cfg.LogLevel = logLevel
	}

	// Validate configuration
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Validate validates the configuration
func (c *Config) Validate() error {
	if c.Server.Addr == "" {
		return fmt.Errorf("server address is required")
	}

	if c.Database.DSN == "" {
		return fmt.Errorf("database DSN is required")
	}

	if c.Nano.RPCEndpoint == "" {
		return fmt.Errorf("Nano RPC endpoint is required")
	}

	if c.Discord.ClientID == "" {
		return fmt.Errorf("Discord client ID is required")
	}

	if c.Discord.ClientSecret == "" {
		return fmt.Errorf("Discord client secret is required")
	}

	return nil
}
