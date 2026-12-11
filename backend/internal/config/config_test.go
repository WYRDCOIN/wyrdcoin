package config

import (
	"os"
	"path/filepath"
	"testing"
)

// envKeys lists every environment variable LoadConfig reads. Tests clear these
// so that a developer's shell environment cannot leak into assertions.
var envKeys = []string{
	"APP_NAME", "APP_ENV", "APP_ENV_FILE",
	"SERVER_HOST", "SERVER_PORT",
	"DATABASE_DSN",
	"NANO_RPC_URL", "NANO_BLOCK_CONFIRMATIONS", "NANO_DEFAULT_REPRESENTATIVE",
	"DISCORD_CLIENT_ID", "DISCORD_CLIENT_SECRET", "DISCORD_REDIRECT_URI",
	"LOG_LEVEL", "LOG_FILE", "LOG_CONSOLE",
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

// missingEnvFile returns a path inside a temporary directory that does not
// exist. Tests use it when they only care about environment variables, so a
// .env file left in the working directory cannot influence the result.
func missingEnvFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "absent.env")
}

// writeEnvFile writes contents to a dotenv fixture in a temporary directory and
// returns its path. Tests must never create ".env" in the working directory: a
// developer's real configuration lives there and LoadConfig would read it.
func writeEnvFile(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "test.env")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("failed to write env fixture: %v", err)
	}

	return path
}

// chdir sets the working directory for the duration of a test and restores it
// afterwards.
func chdir(t *testing.T, dir string) {
	t.Helper()

	original, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to read working directory: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("failed to change directory to %s: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(original); err != nil {
			t.Fatalf("failed to restore working directory: %v", err)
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
	if c.Server.Host != "127.0.0.1" {
		t.Errorf("Server.Host = %q, want %q", c.Server.Host, "127.0.0.1")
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
	if c.Nano.DefaultRepresentative != "" {
		t.Errorf("Nano.DefaultRepresentative = %q, want empty", c.Nano.DefaultRepresentative)
	}
	if c.Logging.Level != "info" {
		t.Errorf("Logging.Level = %q, want %q", c.Logging.Level, "info")
	}
	if c.Logging.File != "" {
		t.Errorf("Logging.File = %q, want empty (no file output by default)", c.Logging.File)
	}
	if !c.Logging.Console {
		t.Error("Logging.Console = false, want true")
	}

	if err := c.Validate(); err != nil {
		t.Errorf("DefaultConfig().Validate() = %v, want nil", err)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	clearEnv(t)

	c, err := LoadConfigFrom(missingEnvFile(t))
	if err != nil {
		t.Fatalf("LoadConfigFrom() error = %v", err)
	}
	if c == nil {
		t.Fatal("LoadConfigFrom() = nil, want config")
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

	t.Setenv("APP_ENV", "staging")
	t.Setenv("SERVER_HOST", "0.0.0.0")
	t.Setenv("SERVER_PORT", "9000")
	t.Setenv("DATABASE_DSN", "staging.db")
	t.Setenv("NANO_RPC_URL", "http://nano:7076")
	t.Setenv("NANO_BLOCK_CONFIRMATIONS", "5")
	t.Setenv("NANO_DEFAULT_REPRESENTATIVE", " wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3 ")
	t.Setenv("DISCORD_CLIENT_ID", "cid")
	t.Setenv("DISCORD_CLIENT_SECRET", "csecret")
	t.Setenv("DISCORD_REDIRECT_URI", "https://example.com/callback")
	t.Setenv("LOG_LEVEL", "debug")

	c, err := LoadConfigFrom(missingEnvFile(t))
	if err != nil {
		t.Fatalf("LoadConfigFrom() error = %v", err)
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
		{"Nano.DefaultRepresentative", c.Nano.DefaultRepresentative, "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"},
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

}

func TestLoadConfigLoggingOptions(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		wantLevel   string
		wantFile    string
		wantConsole bool
		wantErr     bool
	}{
		{
			name:        "console only (default)",
			env:         nil,
			wantLevel:   "info",
			wantFile:    "",
			wantConsole: true,
		},
		{
			name:        "console and file",
			env:         map[string]string{"LOG_LEVEL": "debug", "LOG_FILE": "logs/wyrdcoin.log"},
			wantLevel:   "debug",
			wantFile:    "logs/wyrdcoin.log",
			wantConsole: true,
		},
		{
			name:        "file only",
			env:         map[string]string{"LOG_FILE": "wyrdcoin.log", "LOG_CONSOLE": "false"},
			wantLevel:   "info",
			wantFile:    "wyrdcoin.log",
			wantConsole: false,
		},
		{
			name:    "console disabled without a file",
			env:     map[string]string{"LOG_CONSOLE": "false"},
			wantErr: true,
		},
		{
			name:        "unparsable console value falls back to default",
			env:         map[string]string{"LOG_CONSOLE": "maybe"},
			wantLevel:   "info",
			wantFile:    "",
			wantConsole: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			c, err := LoadConfigFrom(missingEnvFile(t))
			if (err != nil) != tt.wantErr {
				t.Fatalf("LoadConfigFrom() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if c != nil {
					t.Errorf("LoadConfigFrom() = %+v on error, want nil", c)
				}
				return
			}

			if c.Logging.Level != tt.wantLevel {
				t.Errorf("Logging.Level = %q, want %q", c.Logging.Level, tt.wantLevel)
			}
			if c.Logging.File != tt.wantFile {
				t.Errorf("Logging.File = %q, want %q", c.Logging.File, tt.wantFile)
			}
			if c.Logging.Console != tt.wantConsole {
				t.Errorf("Logging.Console = %v, want %v", c.Logging.Console, tt.wantConsole)
			}
		})
	}
}

// TestLoadConfigFromDotEnv loads a dotenv fixture kept in a temporary
// directory rather than in the working directory.
func TestLoadConfigFromDotEnv(t *testing.T) {
	clearEnv(t)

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
LOG_FILE=logs/testing.log
LOG_CONSOLE=false
`
	c, err := LoadConfigFrom(writeEnvFile(t, env))
	if err != nil {
		t.Fatalf("LoadConfigFrom() error = %v", err)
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
	if c.Logging.File != "logs/testing.log" {
		t.Errorf("Logging.File = %q, want %q", c.Logging.File, "logs/testing.log")
	}
	if c.Logging.Console {
		t.Error("Logging.Console = true, want false")
	}
}

// TestLoadConfigUsesDefaultEnvFile loads a dotenv file named ".env" from the
// working directory, which is what LoadConfig does in production. The file is
// created in a temporary directory so a checkout, or a developer's real
// configuration, is never touched.
func TestLoadConfigUsesDefaultEnvFile(t *testing.T) {
	clearEnv(t)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, DefaultEnvFile), []byte("APP_NAME=from-workdir\n"), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", DefaultEnvFile, err)
	}
	chdir(t, dir)

	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if c.App.Name != "from-workdir" {
		t.Errorf("App.Name = %q, want %q", c.App.Name, "from-workdir")
	}
}

func TestLoadConfigUsesSelectedEnvFile(t *testing.T) {
	clearEnv(t)

	profile := writeEnvFile(t, "APP_ENV=beta\nNANO_RPC_URL=http://[::1]:55000\nDATABASE_DSN=wyrd-beta.db\nNANO_DEFAULT_REPRESENTATIVE=wyrd_377dnsahyabt9k1jqc4pkdm5w6yy4fhx833qdhnaxhx1y6t7k98afuymtsd9\n")
	t.Setenv("APP_ENV_FILE", profile)

	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if c.App.Environment != "beta" {
		t.Errorf("App.Environment = %q, want beta", c.App.Environment)
	}
	if c.Nano.RPCURL != "http://[::1]:55000" {
		t.Errorf("Nano.RPCURL = %q, want beta node endpoint", c.Nano.RPCURL)
	}
	if c.Database.DSN != "wyrd-beta.db" {
		t.Errorf("Database.DSN = %q, want wyrd-beta.db", c.Database.DSN)
	}
	if c.Nano.DefaultRepresentative != "wyrd_377dnsahyabt9k1jqc4pkdm5w6yy4fhx833qdhnaxhx1y6t7k98afuymtsd9" {
		t.Errorf("Nano.DefaultRepresentative = %q, want beta genesis representative", c.Nano.DefaultRepresentative)
	}
}

func TestBackendNodeProfiles(t *testing.T) {
	profiles := []struct {
		file        string
		environment string
		rpcURL      string
		database    string
	}{
		{".env.dev.example", "dev", "http://[::1]:45000", "wyrd-dev.db"},
		{".env.beta.example", "beta", "http://[::1]:55000", "wyrd-beta.db"},
	}

	for _, profile := range profiles {
		t.Run(profile.environment, func(t *testing.T) {
			clearEnv(t)
			path := filepath.Join("..", "..", profile.file)
			c, err := LoadConfigFrom(path)
			if err != nil {
				t.Fatalf("LoadConfigFrom(%q) error = %v", path, err)
			}
			if c.App.Environment != profile.environment {
				t.Errorf("App.Environment = %q, want %q", c.App.Environment, profile.environment)
			}
			if c.Nano.RPCURL != profile.rpcURL {
				t.Errorf("Nano.RPCURL = %q, want %q", c.Nano.RPCURL, profile.rpcURL)
			}
			if c.Database.DSN != profile.database {
				t.Errorf("Database.DSN = %q, want %q", c.Database.DSN, profile.database)
			}
		})
	}
}

// TestLoadConfigFromIgnoresWorkingDirectoryDotEnv verifies that only the
// requested dotenv path is consulted: an explicit path elsewhere, and an empty
// path, both skip a ".env" sitting in the working directory.
func TestLoadConfigFromIgnoresWorkingDirectoryDotEnv(t *testing.T) {
	clearEnv(t)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, DefaultEnvFile), []byte("APP_NAME=should-not-load\n"), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", DefaultEnvFile, err)
	}
	chdir(t, dir)

	for _, envFile := range []string{"", missingEnvFile(t)} {
		c, err := LoadConfigFrom(envFile)
		if err != nil {
			t.Fatalf("LoadConfigFrom(%q) error = %v", envFile, err)
		}
		if c.App.Name != DefaultConfig().App.Name {
			t.Errorf("LoadConfigFrom(%q) App.Name = %q, want default %q", envFile, c.App.Name, DefaultConfig().App.Name)
		}
	}
}

// TestLoadConfigFromMissingFileIsNotAnError documents that a configured dotenv
// path that does not exist is tolerated.
func TestLoadConfigFromMissingFileIsNotAnError(t *testing.T) {
	clearEnv(t)

	c, err := LoadConfigFrom(filepath.Join(t.TempDir(), "nested", "absent.env"))
	if err != nil {
		t.Fatalf("LoadConfigFrom() error = %v, want nil for a missing file", err)
	}
	if c == nil {
		t.Fatal("LoadConfigFrom() = nil, want config")
	}
}

func TestLoadConfigInvalidValueFallsBackToDefault(t *testing.T) {
	clearEnv(t)

	// A non-numeric port should not be fatal; the default is used instead.
	t.Setenv("SERVER_PORT", "not-a-number")

	c, err := LoadConfigFrom(missingEnvFile(t))
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if c.Server.Port != DefaultConfig().Server.Port {
		t.Errorf("Server.Port = %d, want default %d", c.Server.Port, DefaultConfig().Server.Port)
	}
}

func TestLoadConfigInvalidLogLevel(t *testing.T) {
	clearEnv(t)

	c, err := LoadConfigFrom(writeEnvFile(t, "LOG_LEVEL=verbose\n"))
	if err == nil {
		t.Fatalf("LoadConfigFrom() expected error for invalid log level, got config: %+v", c)
	}
	if c != nil {
		t.Errorf("LoadConfigFrom() config = %+v on error, want nil", c)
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
			name:    "invalid default representative",
			mutate:  func(c *Config) { c.Nano.DefaultRepresentative = "not-an-account" },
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
			name: "console output disabled without a log file",
			mutate: func(c *Config) {
				c.Logging.Console = false
				c.Logging.File = ""
			},
			wantErr: true,
		},
		{
			name: "console output disabled with a log file",
			mutate: func(c *Config) {
				c.Logging.Console = false
				c.Logging.File = "wyrdcoin.log"
			},
			wantErr: false,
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

func TestGetEnvBool(t *testing.T) {
	tests := []struct {
		name string
		set  string
		def  bool
		want bool
	}{
		{name: "true", set: "true", def: false, want: true},
		{name: "false", set: "false", def: true, want: false},
		{name: "numeric one", set: "1", def: false, want: true},
		{name: "numeric zero", set: "0", def: true, want: false},
		{name: "uppercase TRUE", set: "TRUE", def: false, want: true},
		{name: "invalid falls back to true", set: "maybe", def: true, want: true},
		{name: "invalid falls back to false", set: "yes", def: false, want: false},
		{name: "empty falls back to true", set: "", def: true, want: true},
		{name: "empty falls back to false", set: "", def: false, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONFIG_TEST_BOOL", tt.set)
			if got := getEnvBool("CONFIG_TEST_BOOL", tt.def); got != tt.want {
				t.Errorf("getEnvBool(%q=%q, default %v) = %v, want %v", "CONFIG_TEST_BOOL", tt.set, tt.def, got, tt.want)
			}
		})
	}

	t.Run("missing key", func(t *testing.T) {
		if got := getEnvBool("CONFIG_TEST_BOOL_MISSING", true); !got {
			t.Error("getEnvBool() = false, want default true")
		}
	})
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
