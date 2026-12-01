package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wyrdcoin/backend/internal/logging"
)

// setTestEnv pins every environment variable NewApplication reads, so neither
// the developer's shell nor a real .env file in the working directory can
// influence a test. godotenv only applies file values to variables that are
// absent from the environment, so defining each key - even as an empty string,
// which internal/config treats as unset - keeps .env out of the picture.
func setTestEnv(t *testing.T) {
	t.Helper()

	t.Setenv("LOG_LEVEL", "info")
	t.Setenv("LOG_CONSOLE", "true")
	t.Setenv("LOG_FILE", "") // empty selects console-only logging

	t.Setenv("SERVER_HOST", "localhost")
	t.Setenv("SERVER_PORT", "8080")
	t.Setenv("DATABASE_DSN", "test.db")
	t.Setenv("NANO_RPC_URL", "http://localhost:7076")
	t.Setenv("DISCORD_CLIENT_ID", "test-id")
	t.Setenv("DISCORD_CLIENT_SECRET", "test-secret")
	t.Setenv("DISCORD_REDIRECT_URI", "http://localhost:8080/auth/callback")
}

// TestNewApplication tests that the application can be created with stub dependencies
func TestNewApplication(t *testing.T) {
	setTestEnv(t)

	app, err := NewApplication()
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	if app == nil {
		t.Fatal("Application should not be nil")
	}
	if app.config == nil {
		t.Fatal("Application config should not be nil")
	}
	if app.logger == nil {
		t.Fatal("Application logger should not be nil")
	}
	if app.db == nil {
		t.Fatal("Application db should not be nil")
	}
	if app.router == nil {
		t.Fatal("Application router should not be nil")
	}
	callback := httptest.NewRecorder()
	app.router.ServeHTTP(callback, httptest.NewRequest(http.MethodGet, "/auth/callback", nil))
	if callback.Code != http.StatusBadRequest {
		t.Errorf("/auth/callback status = %d, want %d for missing OAuth state", callback.Code, http.StatusBadRequest)
	}
}

// TestNewApplicationUsesEnvConfig verifies the loaded config reflects the environment.
func TestNewApplicationUsesEnvConfig(t *testing.T) {
	setTestEnv(t)
	t.Setenv("SERVER_PORT", "9100")
	t.Setenv("APP_ENV", "test")

	app, err := NewApplication()
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	if app.config.Server.Port != 9100 {
		t.Errorf("Server.Port = %d, want %d", app.config.Server.Port, 9100)
	}
	if app.config.App.Environment != "test" {
		t.Errorf("App.Environment = %q, want %q", app.config.App.Environment, "test")
	}
}

// TestNewApplicationFileLogging verifies that the logger is wired to the
// configured level and destinations, and that Close releases the log file.
func TestNewApplicationFileLogging(t *testing.T) {
	setTestEnv(t)

	path := filepath.Join(t.TempDir(), "logs", "wyrdcoin.log")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FILE", path)
	t.Setenv("LOG_CONSOLE", "false")

	app, err := NewApplication()
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	if got := app.logger.Level(); got != logging.LevelDebug {
		t.Errorf("logger.Level() = %v, want %v", got, logging.LevelDebug)
	}

	app.logger.Info("hello from main")

	if err := app.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !strings.Contains(string(data), "[INFO] hello from main") {
		t.Errorf("log file = %q, want it to contain the info record", string(data))
	}
}

// TestNewApplicationRejectsDisabledLogOutput verifies configuration refuses a
// setup where every log destination is turned off.
func TestNewApplicationRejectsDisabledLogOutput(t *testing.T) {
	setTestEnv(t)
	t.Setenv("LOG_CONSOLE", "false")

	app, err := NewApplication()
	if err == nil {
		defer app.Close()
		t.Fatal("NewApplication() = nil error, want configuration error")
	}
	if app != nil {
		t.Errorf("NewApplication() = %v on error, want nil", app)
	}
}

// TestNewApplicationRejectsInvalidLogLevel verifies bad log levels surface as
// startup errors instead of silently falling back.
func TestNewApplicationRejectsInvalidLogLevel(t *testing.T) {
	setTestEnv(t)
	t.Setenv("LOG_LEVEL", "verbose")

	app, err := NewApplication()
	if err == nil {
		defer app.Close()
		t.Fatal("NewApplication() = nil error, want configuration error")
	}
}

// TestApplicationRun tests that the application can start and stop.
// It only verifies construction, because Run blocks until a signal and
// calls os.Exit on failure.
func TestApplicationRun(t *testing.T) {
	setTestEnv(t)

	app, err := NewApplication()
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	if app == nil {
		t.Fatal("Application should not be nil")
	}
	if app.config == nil {
		t.Fatal("Application config should not be nil")
	}
	if app.logger == nil {
		t.Fatal("Application logger should not be nil")
	}
	if app.db == nil {
		t.Fatal("Application db should not be nil")
	}
	if app.router == nil {
		t.Fatal("Application router should not be nil")
	}
}
