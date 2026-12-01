// Package config provides configuration management for the WYRDCOIN backend.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// Config holds all application configuration.
type Config struct {
	// Server configuration
	Server struct {
		Host string
		Port int
	}

	// Database configuration
	Database struct {
		DSN string // SQLite DSN
	}

	// Nano blockchain RPC configuration
	Nano struct {
		RPCURL             string
		BlockConfirmations int
	}

	// Discord OAuth configuration
	Discord struct {
		ClientID     string
		ClientSecret string
		RedirectURI  string
		Scopes       []string
	}

	// Logging configuration
	Logging struct {
		Level string // debug, info, warn, error
	}

	// Application settings
	App struct {
		Name        string
		Environment string // development, staging, production
	}
}

// DefaultConfig returns a Config with all default values.
func DefaultConfig() *Config {
	return &Config{
		Server: struct {
			Host string
			Port int
		}{
			Host: "localhost",
			Port: 8080,
		},
		Database: struct{ DSN string }{
			DSN: "wyrdcoin.db",
		},
		Nano: struct {
			RPCURL             string
			BlockConfirmations int
		}{
			RPCURL:             "http://localhost:7076",
			BlockConfirmations: 1,
		},
		Discord: struct {
			ClientID     string
			ClientSecret string
			RedirectURI  string
			Scopes       []string
		}{
			ClientID:     "",
			ClientSecret: "",
			RedirectURI:  "http://localhost:8080/auth/callback",
			Scopes:       []string{"identify", "email"},
		},
		Logging: struct{ Level string }{
			Level: "info",
		},
		App: struct {
			Name        string
			Environment string
		}{
			Name:        "wyrdcoin-backend",
			Environment: "development",
		},
	}
}

// LoadConfig loads configuration from environment variables and a .env file.
func LoadConfig() (*Config, error) {
	// Load .env file if it exists
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to load .env file: %w", err)
	}

	config := DefaultConfig()

	// Override with environment variables
	config.App.Name = getEnv("APP_NAME", config.App.Name)
	config.App.Environment = getEnv("APP_ENV", config.App.Environment)

	config.Server.Host = getEnv("SERVER_HOST", config.Server.Host)
	config.Server.Port = getEnvInt("SERVER_PORT", config.Server.Port)

	config.Database.DSN = getEnv("DATABASE_DSN", config.Database.DSN)

	config.Nano.RPCURL = getEnv("NANO_RPC_URL", config.Nano.RPCURL)
	config.Nano.BlockConfirmations = getEnvInt("NANO_BLOCK_CONFIRMATIONS", config.Nano.BlockConfirmations)

	config.Discord.ClientID = getEnv("DISCORD_CLIENT_ID", config.Discord.ClientID)
	config.Discord.ClientSecret = getEnv("DISCORD_CLIENT_SECRET", config.Discord.ClientSecret)
	config.Discord.RedirectURI = getEnv("DISCORD_REDIRECT_URI", config.Discord.RedirectURI)
	config.Discord.Scopes = parseEnvStringArray("DISCORD_SCOPES", config.Discord.Scopes)

	config.Logging.Level = getEnv("LOG_LEVEL", config.Logging.Level)

	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}

	return config, nil
}

// Validate validates the configuration.
func (c *Config) Validate() error {
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return fmt.Errorf("server port must be between 1 and 65535, got: %d", c.Server.Port)
	}

	if c.Database.DSN == "" {
		return fmt.Errorf("database DSN cannot be empty")
	}

	if c.Nano.RPCURL == "" {
		return fmt.Errorf("Nano RPC URL cannot be empty")
	}

	if c.Discord.ClientID != "" {
		// If ClientID is set, ClientSecret and RedirectURI must also be set
		if c.Discord.ClientSecret == "" {
			return fmt.Errorf("Discord client secret cannot be empty when client ID is set")
		}
		if c.Discord.RedirectURI == "" {
			return fmt.Errorf("Discord redirect URI cannot be empty when client ID is set")
		}
	}

	if c.Logging.Level != "" && !isValidLogLevel(c.Logging.Level) {
		return fmt.Errorf("invalid log level: %s (must be one of: debug, info, warn, error)", c.Logging.Level)
	}

	return nil
}

// getEnv retrieves an environment variable or returns the default value.
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// getEnvInt retrieves an environment variable as an integer or returns the default value.
func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if num, err := strconv.ParseInt(value, 10, 32); err == nil {
			return int(num)
		}
	}
	return defaultValue
}

// parseEnvStringArray parses a comma-separated environment variable into a string array.
func parseEnvStringArray(key string, defaultValue []string) []string {
	if value := os.Getenv(key); value != "" {
		var result []string
		for _, v := range strings.Split(value, ",") {
			v = strings.TrimSpace(v)
			if v != "" {
				result = append(result, v)
			}
		}
		if len(result) > 0 {
			return result
		}
	}
	return defaultValue
}

// isValidLogLevel checks if the log level is valid.
func isValidLogLevel(level string) bool {
	validLevels := map[string]bool{
		"debug": true,
		"info":  true,
		"warn":  true,
		"error": true,
	}
	return validLevels[strings.ToLower(level)]
}
