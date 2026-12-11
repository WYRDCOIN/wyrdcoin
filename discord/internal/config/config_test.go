package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRequiresBotToken(t *testing.T) {
	t.Setenv(EnvBotToken, "")
	t.Setenv(EnvFile, "")

	if _, err := Load(); err == nil {
		t.Fatal("expected error when bot token is missing")
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv(EnvBotToken, "token")
	t.Setenv(EnvAPIBaseURL, "")
	t.Setenv(EnvGuildID, "")
	t.Setenv(EnvFile, "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.BotToken != "token" {
		t.Errorf("BotToken = %q, want token", cfg.BotToken)
	}
	if cfg.GuildID != "" {
		t.Errorf("GuildID = %q, want empty for global commands", cfg.GuildID)
	}
	if cfg.APIBaseURL != defaultAPIBaseURL {
		t.Errorf("APIBaseURL = %q, want %q", cfg.APIBaseURL, defaultAPIBaseURL)
	}
	if cfg.BotSharedSecret != "" {
		t.Errorf("BotSharedSecret = %q, want empty", cfg.BotSharedSecret)
	}
	if cfg.WebWalletURL != "" {
		t.Errorf("WebWalletURL = %q, want empty when unset", cfg.WebWalletURL)
	}
}

func TestLoadGuildID(t *testing.T) {
	t.Setenv(EnvBotToken, "token")
	t.Setenv(EnvGuildID, " 123456789012345678 ")
	t.Setenv(EnvFile, "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.GuildID != "123456789012345678" {
		t.Errorf("GuildID = %q, want trimmed ID", cfg.GuildID)
	}
}

func TestLoadWebWalletURL(t *testing.T) {
	t.Setenv(EnvBotToken, "token")
	t.Setenv(EnvWebWalletURL, "  http://localhost:8000/  ")
	t.Setenv(EnvFile, "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.WebWalletURL != "http://localhost:8000/" {
		t.Errorf("WebWalletURL = %q, want the trimmed URL", cfg.WebWalletURL)
	}
}

func TestLoadFromEnvFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	content := "DISCORD_BOT_TOKEN=file-token\nWYRDCOIN_API_URL=http://backend:8080\nWYRDCOIN_BOT_SHARED_SECRET=shh\n"
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvFile, envFile)
	// Unset (not empty) so godotenv applies the file's values.
	os.Unsetenv(EnvBotToken)
	os.Unsetenv(EnvAPIBaseURL)
	os.Unsetenv(EnvBotSharedSecret)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.BotToken != "file-token" {
		t.Errorf("BotToken = %q, want file-token", cfg.BotToken)
	}
	if cfg.APIBaseURL != "http://backend:8080" {
		t.Errorf("APIBaseURL = %q", cfg.APIBaseURL)
	}
	if cfg.BotSharedSecret != "shh" {
		t.Errorf("BotSharedSecret = %q", cfg.BotSharedSecret)
	}
}

func TestLoadProcessEnvOverridesFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	if err := os.WriteFile(envFile, []byte("DISCORD_BOT_TOKEN=file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvFile, envFile)
	t.Setenv(EnvBotToken, "env-token")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.BotToken != "env-token" {
		t.Errorf("BotToken = %q, want env-token", cfg.BotToken)
	}
}
