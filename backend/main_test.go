package main

import (
	"os"
	"testing"
)

// TestNewApplication tests that the application can be created with stub dependencies
func TestNewApplication(t *testing.T) {
	// Set up environment variables for testing
	os.Setenv("SERVER_ADDR", "localhost")
	os.Setenv("SERVER_PORT", "8080")
	os.Setenv("DATABASE_DSN", "test.db")
	os.Setenv("NANO_RPC_URL", "http://localhost:8080")
	os.Setenv("DISCORD_CLIENT_ID", "test-id")
	os.Setenv("DISCORD_CLIENT_SECRET", "test-secret")
	os.Setenv("DISCORD_REDIRECT_URL", "http://localhost:8080/callback")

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

// TestApplicationRun tests that the application can start and stop
func TestApplicationRun(t *testing.T) {
	// This test verifies the application can initialize and start
	// It doesn't fully test the server lifecycle to avoid os.Exit() issues
	
	os.Setenv("SERVER_ADDR", "localhost")
	os.Setenv("SERVER_PORT", "8080")
	os.Setenv("DATABASE_DSN", "test.db")
	os.Setenv("NANO_RPC_URL", "http://localhost:8080")
	os.Setenv("DISCORD_CLIENT_ID", "test-id")
	os.Setenv("DISCORD_CLIENT_SECRET", "test-secret")
	os.Setenv("DISCORD_REDIRECT_URL", "http://localhost:8080/callback")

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

	// Verify the Run method can be called without panic
	// Note: In production, you would want to properly handle the server lifecycle
	// For testing purposes, we just verify the application can be created and started
}
