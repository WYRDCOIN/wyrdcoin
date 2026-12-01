package tests

import (
	"context"
	"os"
	"testing"
)

func TestSetupTest(t *testing.T) {
	setup := SetupTest(t)

	if setup.Config == nil {
		t.Fatal("expected test config")
	}
	if setup.Connection == nil {
		t.Fatal("expected test database connection")
	}
	if setup.Config.Database.DSN != setup.DatabasePath {
		t.Errorf("config DSN = %q, want %q", setup.Config.Database.DSN, setup.DatabasePath)
	}
	if setup.Connection.Database() != setup.DatabasePath {
		t.Errorf("connection database = %q, want %q", setup.Connection.Database(), setup.DatabasePath)
	}
	if _, err := os.Stat(setup.DatabasePath); err != nil {
		t.Errorf("database file should exist after the database is opened, stat error = %v", err)
	}
	if err := setup.Connection.Close(); err != nil {
		t.Errorf("close test database: %v", err)
	}

	ctx := context.Background()
	if err := setup.Connection.Ping(ctx); err == nil {
		t.Error("Ping() after Close() error = nil, want an error")
	}
}

func TestCleanupTest(t *testing.T) {
	databasePath := t.TempDir() + "/test.db"
	if err := os.WriteFile(databasePath, []byte("test"), 0600); err != nil {
		t.Fatalf("create test database file: %v", err)
	}

	CleanupTest(t, &TestSetup{DatabasePath: databasePath})
	if _, err := os.Stat(databasePath); !os.IsNotExist(err) {
		t.Errorf("database file should be removed, stat error = %v", err)
	}

	CleanupTest(t, nil)
	CleanupTest(t, &TestSetup{})
}
