package config

import (
	"os"
	"testing"
)

// envKeys lists every environment variable LoadConfig reads. Tests clear these
// so that a developer's shell environment cannot leak into assertions.
var envKeys = []string{
	"APP_NAME", "APP_ENV",
	"SERVER_HOST", "SERVER_PORT",
	"DATABASE_DSN",
	"NANO_RPC_URL", "NANO_BLOCK_CONFIRMATIONS",
	"DISCORD_CLIENT_ID", "DISCORD_CLIENT_SECRET", "DISCORD_REDIRECT_URI", "DISCORD_SCOPES",
	"LOG_LEVEL",
}

// clearEnv unsets all config variables for the duration of a test and restores
// them afterwards. It must truly unset (rather than set to empty) so that
// godotenv.Load can populate values from a .env file.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range envKeys {
		unsetAndRestore(t, key)
	}
}

func unsetAndRestore(t *testing.T, key string) {
	t.Helper()
	original, existed := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("failed to unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if existed {
			os.Setenv(key, original)
		} else {
			os.Unsetenv(key)
		}
	})
}

// validConfig returns a fully populated config used as the base for
// validation table tests.
func validConfig() *Config {
	c := DefaultConfig()
	c.Discord.ClientID = "test-client-id"
	c.Discord.ClientSecret = "test-client-secret"
	c.Discord.RedirectURI = "http://localhost:8080/auth/callback"
	return c
}

func TestDefaultConfig(t *testing.T) {
	c := DefaultConfig()

	if c.App.Name != "wyrdcoin-backend" {
		t.Errorf("App.Name = %q, want %q", c.App.Name, "wyrdcoin-backend")
	}
	if c.App.Environment != "development" {
		t.Errorf("App.Environment = %q, want %q", c.App.Environment, "development")
	}
	if c.Server.Host != "localhost" {
		t.Errorf("Server.Host = %q, want %q", c.Server.Host, "localhost")
	}
	if c.Server.Port != 8080 {
		t.Errorf("Server.Port = %d, want %d", c.Server.Port, 8080)
	}
	if c.Database.DSN != "wyrdcoin.db" {
		t.Errorf("Database.DSN = %q, want %q", c.Database.DSN, "wyrdcoin.db")
	}
	if c.Nano.RPCURL == "" {
		t.Error("Nano.RPCURL should have a default value")
	}
	if c.Nano.BlockConfirmations != 1 {
		t.Errorf("Nano.BlockConfirmations = %d, want %d", c.Nano.BlockConfirmations, 1)
	}
	if len(c.Discord.Scopes) != 2 {
		t.Errorf("len(Discord.Scopes) = %d, want %d", len(c.Discord.Scopes), 2)
	}
	if c.Logging.Level != "info" {
		t.Errorf("Logging.Level = %q, want %q", c.Logging.Level, "info")
	}

	if err := c.Validate(); err != nil {
		t.Errorf("DefaultConfig().Validate() = %v, want nil", err)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	clearEnv(t)
	os.Remove(".env") // don't pick up a stray .env from the working directory

	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	defaults := DefaultConfig()
	if c.App.Environment != defaults.App.Environment {
		t.Errorf("App.Environment = %q, want %q", c.App.Environment, defaults.App.Environment)
	}
	if c.Server.Port != defaults.Server.Port {
		t.Errorf("Server.Port = %d, want %d", c.Server.Port, defaults.Server.Port)
	}
	if c.Database.DSN != defaults.Database.DSN {
		t.Errorf("Database.DSN = %q, want %q", c.Database.DSN, defaults.Database.DSN)
	}
}

func TestLoadConfigFromEnvVars(t *testing.T) {
	clearEnv(t)
	os.Remove(".env")

	t.Setenv("APP_ENV", "staging")
	t.Setenv("SERVER_HOST", "0.0.0.0")
	t.Setenv("SERVER_PORT", "9000")
	t.Setenv("DATABASE_DSN", "staging.db")
	t.Setenv("NANO_RPC_URL", "http://nano:7076")
	t.Setenv("NANO_BLOCK_CONFIRMATIONS", "5")
	t.Setenv("DISCORD_CLIENT_ID", "cid")
	t.Setenv("DISCORD_CLIENT_SECRET", "csecret")
	t.Setenv("DISCORD_REDIRECT_URI", "https://example.com/callback")
	t.Setenv("DISCORD_SCOPES", "identify, email")
	t.Setenv("LOG_LEVEL", "debug")

	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	checks := []struct {
		name string
		got  any
		want any
	}{
		{"App.Environment", c.App.Environment, "staging"},
		{"Server.Host", c.Server.Host, "0.0.0.0"},
		{"Server.Port", c.Server.Port, 9000},
		{"Database.DSN", c.Database.DSN, "staging.db"},
		{"Nano.RPCURL", c.Nano.RPCURL, "http://nano:7076"},
		{"Nano.BlockConfirmations", c.Nano.BlockConfirmations, 5},
		{"Discord.ClientID", c.Discord.ClientID, "cid"},
		{"Discord.ClientSecret", c.Discord.ClientSecret, "csecret"},
		{"Discord.RedirectURI", c.Discord.RedirectURI, "https://example.com/callback"},
		{"Logging.Level", c.Logging.Level, "debug"},
	}
	for _, chk := range checks {
		if chk.got != chk.want {
			t.Errorf("%s = %v, want %v", chk.name, chk.got, chk.want)
		}
	}

	if len(c.Discord.Scopes) != 2 || c.Discord.Scopes[0] != "identify" || c.Discord.Scopes[1] != "email" {
		t.Errorf("Discord.Scopes = %v, want [identify email]", c.Discord.Scopes)
	}
}

func TestLoadConfigFromDotEnv(t *testing.T) {
	clearEnv(t)
	os.Remove(".env")
	defer os.Remove(".env")

	env := `
APP_NAME=wyrdcoin-test
APP_ENV=testing
SERVER_PORT=7001
DATABASE_DSN=testing.db
NANO_RPC_URL=http://localhost:7077
DISCORD_CLIENT_ID=dotenv-client-id
DISCORD_CLIENT_SECRET=dotenv-client-secret
DISCORD_REDIRECT_URI=http://localhost:7001/auth/callback
LOG_LEVEL=warn
`
	if err := os.WriteFile(".env", []byte(env), 0o644); err != nil {
		t.Fatalf("failed to write .env: %v", err)
	}

	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	if c.App.Name != "wyrdcoin-test" {
		t.Errorf("App.Name = %q, want %q", c.App.Name, "wyrdcoin-test")
	}
	if c.App.Environment != "testing" {
		t.Errorf("App.Environment = %q, want %q", c.App.Environment, "testing")
	}
	if c.Server.Port != 7001 {
		t.Errorf("Server.Port = %d, want %d", c.Server.Port, 7001)
	}
	if c.Database.DSN != "testing.db" {
		t.Errorf("Database.DSN = %q, want %q", c.Database.DSN, "testing.db")
	}
	if c.Logging.Level != "warn" {
		t.Errorf("Logging.Level = %q, want %q", c.Logging.Level, "warn")
	}
}

func TestLoadConfigInvalidValueFallsBackToDefault(t *testing.T) {
	clearEnv(t)
	os.Remove(".env")

	// A non-numeric port should not be fatal; the default is used instead.
	t.Setenv("SERVER_PORT", "not-a-number")

	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if c.Server.Port != DefaultConfig().Server.Port {
		t.Errorf("Server.Port = %d, want default %d", c.Server.Port, DefaultConfig().Server.Port)
	}
}

func TestLoadConfigInvalidLogLevel(t *testing.T) {
	clearEnv(t)
	os.Remove(".env")
	defer os.Remove(".env")

	if err := os.WriteFile(".env", []byte("LOG_LEVEL=verbose\n"), 0o644); err != nil {
		t.Fatalf("failed to write .env: %v", err)
	}

	c, err := LoadConfig()
	if err == nil {
		t.Fatalf("LoadConfig() expected error for invalid log level, got config: %+v", c)
	}
	if c != nil {
		t.Errorf("LoadConfig() config = %+v on error, want nil", c)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{name: "valid config", mutate: func(*Config) {}, wantErr: false},
		{
			name:    "port above range",
			mutate:  func(c *Config) { c.Server.Port = 70000 },
			wantErr: true,
		},
		{
			name:    "port zero",
			mutate:  func(c *Config) { c.Server.Port = 0 },
			wantErr: true,
		},
		{
			name:    "port negative",
			mutate:  func(c *Config) { c.Server.Port = -1 },
			wantErr: true,
		},
		{
			name:    "empty database DSN",
			mutate:  func(c *Config) { c.Database.DSN = "" },
			wantErr: true,
		},
		{
			name:    "empty Nano RPC URL",
			mutate:  func(c *Config) { c.Nano.RPCURL = "" },
			wantErr: true,
		},
		{
			name: "Discord secret missing while ID set",
			mutate: func(c *Config) {
				c.Discord.ClientID = "id"
				c.Discord.ClientSecret = ""
			},
			wantErr: true,
		},
		{
			name: "Discord redirect URI missing while ID set",
			mutate: func(c *Config) {
				c.Discord.ClientID = "id"
				c.Discord.RedirectURI = ""
			},
			wantErr: true,
		},
		{
			name: "Discord entirely unset is allowed",
			mutate: func(c *Config) {
				c.Discord.ClientID = ""
				c.Discord.ClientSecret = ""
				c.Discord.RedirectURI = ""
			},
			wantErr: false,
		},
		{
			name:    "invalid log level",
			mutate:  func(c *Config) { c.Logging.Level = "verbose" },
			wantErr: true,
		},
		{
			name:    "uppercase log level is accepted",
			mutate:  func(c *Config) { c.Logging.Level = "ERROR" },
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := validConfig()
			tt.mutate(c)

			err := c.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestGetEnv(t *testing.T) {
	t.Setenv("CONFIG_TEST_VALUE", "from-env")
	t.Setenv("CONFIG_TEST_EMPTY", "")

	if got := getEnv("CONFIG_TEST_VALUE", "fallback"); got != "from-env" {
		t.Errorf("getEnv() = %q, want %q", got, "from-env")
	}
	if got := getEnv("CONFIG_TEST_EMPTY", "fallback"); got != "fallback" {
		t.Errorf("getEnv() = %q, want %q", got, "fallback")
	}
	if got := getEnv("CONFIG_TEST_MISSING", "fallback"); got != "fallback" {
		t.Errorf("getEnv() = %q, want %q", got, "fallback")
	}
}

func TestGetEnvInt(t *testing.T) {
	tests := []struct {
		name string
		set  string
		want int
	}{
		{name: "valid", set: "9090", want: 9090},
		{name: "zero", set: "0", want: 0},
		{name: "invalid", set: "abc", want: 8080},
		{name: "float", set: "1.5", want: 8080},
		{name: "empty", set: "", want: 8080},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONFIG_TEST_INT", tt.set)
			if got := getEnvInt("CONFIG_TEST_INT", 8080); got != tt.want {
				t.Errorf("getEnvInt() = %d, want %d", got, tt.want)
			}
		})
	}

	t.Run("missing key", func(t *testing.T) {
		if got := getEnvInt("CONFIG_TEST_INT_MISSING", 8080); got != 8080 {
			t.Errorf("getEnvInt() = %d, want %d", got, 8080)
		}
	})
}

func TestParseEnvStringArray(t *testing.T) {
	defaults := []string{"identify", "email"}

	tests := []struct {
		name string
		set  string
		want []string
	}{
		{name: "no env var", set: "", want: defaults},
		{name: "whitespace only", set: "   ", want: defaults},
		{name: "single value", set: "identify", want: []string{"identify"}},
		{name: "multiple values", set: "identify,email", want: []string{"identify", "email"}},
		{name: "trims spaces", set: " identify , email ", want: []string{"identify", "email"}},
		{name: "skips empty entries", set: "identify,,email", want: []string{"identify", "email"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONFIG_TEST_SCOPES", tt.set)

			got := parseEnvStringArray("CONFIG_TEST_SCOPES", defaults)
			if len(got) != len(tt.want) {
				t.Fatalf("parseEnvStringArray() = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("parseEnvStringArray() = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestIsValidLogLevel(t *testing.T) {
	tests := []struct {
		level string
		want  bool
	}{
		{"debug", true},
		{"info", true},
		{"warn", true},
		{"error", true},
		{"DEBUG", true},
		{"Info", true},
		{"WaRn", true},
		{"invalid", false},
		{"trace", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.level, func(t *testing.T) {
			if got := isValidLogLevel(tt.level); got != tt.want {
				t.Errorf("isValidLogLevel(%q) = %v, want %v", tt.level, got, tt.want)
			}
		})
	}
}
