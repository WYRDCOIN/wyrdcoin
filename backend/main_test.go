package main

import (
	"testing"
)

// setTestEnv configures the environment variables NewApplication needs.
// Values use the same variable names that internal/config reads.
func setTestEnv(t *testing.T) {
	t.Helper()
	t.Setenv("SERVER_HOST", "localhost")
	t.Setenv("SERVER_PORT", "8080")
	t.Setenv("DATABASE_DSN", "test.db")
	t.Setenv("NANO_RPC_URL", "http://localhost:7076")
	t.Setenv("DISCORD_CLIENT_ID", "test-id")
	t.Setenv("DISCORD_CLIENT_SECRET", "test-secret")
	t.Setenv("DISCORD_REDIRECT_URI", "http://localhost:8080/callback")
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
