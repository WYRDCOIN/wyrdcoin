// Package config provides configuration management for the WYRDCOIN backend.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"

	"github.com/wyrdcoin/backend/internal/blockchain"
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
		RPCURL                string
		BlockConfirmations    int
		DefaultRepresentative string
	}

	// Discord OAuth configuration
	Discord struct {
		ClientID     string
		ClientSecret string
		RedirectURI  string
	}

	// Logging configuration
	Logging struct {
		Level   string // debug, info, warn, error
		File    string // optional log file path; empty means no file output
		Console bool   // write log records to stdout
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
			Host: "127.0.0.1",
			Port: 8080,
		},
		Database: struct{ DSN string }{
			DSN: "wyrdcoin.db",
		},
		Nano: struct {
			RPCURL                string
			BlockConfirmations    int
			DefaultRepresentative string
		}{
			RPCURL:             "http://localhost:7076",
			BlockConfirmations: 1,
		},
		Discord: struct {
			ClientID     string
			ClientSecret string
			RedirectURI  string
		}{
			ClientID:     "",
			ClientSecret: "",
			RedirectURI:  "http://localhost:8000/api/auth/callback",
		},
		Logging: struct {
			Level   string
			File    string
			Console bool
		}{
			Level:   "info",
			File:    "",
			Console: true,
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

// DefaultEnvFile is the dotenv file LoadConfig reads from the working
// directory when APP_ENV_FILE is not set.
const DefaultEnvFile = ".env"

// LoadConfig loads configuration from environment variables, seeding them
// from APP_ENV_FILE or DefaultEnvFile when the selected file exists.
func LoadConfig() (*Config, error) {
	return LoadConfigFrom(getEnv("APP_ENV_FILE", DefaultEnvFile))
}

// LoadConfigFrom loads configuration from environment variables, seeding them
// from the dotenv file at envFile when that file exists. A missing file is not
// an error, and an empty envFile skips dotenv loading entirely.
//
// Values already present in the environment win over the file, so tests stay
// deterministic by clearing only the variables they assert on and pointing this
// at a fixture, rather than writing ".env" into the working directory.
func LoadConfigFrom(envFile string) (*Config, error) {
	if envFile != "" {
		if err := godotenv.Load(envFile); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("failed to load .env file %q: %w", envFile, err)
		}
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
	config.Nano.DefaultRepresentative = strings.TrimSpace(getEnv("NANO_DEFAULT_REPRESENTATIVE", config.Nano.DefaultRepresentative))

	config.Discord.ClientID = getEnv("DISCORD_CLIENT_ID", config.Discord.ClientID)
	config.Discord.ClientSecret = getEnv("DISCORD_CLIENT_SECRET", config.Discord.ClientSecret)
	config.Discord.RedirectURI = getEnv("DISCORD_REDIRECT_URI", config.Discord.RedirectURI)

	config.Logging.Level = getEnv("LOG_LEVEL", config.Logging.Level)
	config.Logging.File = getEnv("LOG_FILE", config.Logging.File)
	config.Logging.Console = getEnvBool("LOG_CONSOLE", config.Logging.Console)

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
	if c.Nano.DefaultRepresentative != "" {
		if err := blockchain.ValidateAccountAddress(c.Nano.DefaultRepresentative); err != nil {
			return fmt.Errorf("invalid NANO_DEFAULT_REPRESENTATIVE: %w", err)
		}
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

	if !c.Logging.Console && c.Logging.File == "" {
		return fmt.Errorf("logging output is disabled: set LOG_FILE or keep LOG_CONSOLE enabled")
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

// getEnvBool retrieves an environment variable as a boolean or returns the
// default value when it is unset or unparsable.
func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseBool(value); err == nil {
			return parsed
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
