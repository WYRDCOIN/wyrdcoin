package tests

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wyrdcoin/backend/internal/config"
	"github.com/wyrdcoin/backend/internal/db"
)

// TestSetup contains resources shared by tests that need configuration and a database connection.
type TestSetup struct {
	Config       *config.Config
	Connection   *db.Connection
	DatabasePath string
}

// SetupTest creates an isolated configuration and database connection for a test.
// The temporary database file is removed automatically when the test completes.
func SetupTest(t *testing.T) *TestSetup {
	t.Helper()

	databasePath := filepath.Join(t.TempDir(), "test.db")
	cfg := config.DefaultConfig()
	cfg.Database.DSN = databasePath

	connection, err := db.Connect(db.DatabaseConfig{DSN: cfg.Database.DSN})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}

	return &TestSetup{
		Config:       cfg,
		Connection:   connection,
		DatabasePath: databasePath,
	}
}

// CleanupTest removes the test database file when it exists.
// SetupTest uses t.TempDir, so explicit cleanup is only needed for callers that use this helper directly.
func CleanupTest(t *testing.T, setup *TestSetup) {
	t.Helper()
	if setup == nil || setup.DatabasePath == "" {
		return
	}
	if err := os.Remove(setup.DatabasePath); err != nil && !os.IsNotExist(err) {
		t.Errorf("remove test database %q: %v", setup.DatabasePath, err)
	}
}
