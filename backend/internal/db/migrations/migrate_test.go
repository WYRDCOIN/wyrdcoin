package migrations

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestUpCreatesSchemaAndIsIdempotent(t *testing.T) {
	database := openTestDatabase(t)

	if err := Up(database); err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	if err := Up(database); err != nil {
		t.Fatalf("second Up() error = %v", err)
	}

	for _, table := range []string{"users", "wallets", "transactions", "schema_migrations"} {
		var count int
		err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count)
		if err != nil {
			t.Fatalf("check for table %q: %v", table, err)
		}
		if count != 1 {
			t.Errorf("table %q count = %d, want 1", table, count)
		}
	}

	for _, index := range []string{"idx_wallets_user_id", "idx_transactions_user_id", "idx_transactions_hash"} {
		var count int
		err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, index).Scan(&count)
		if err != nil {
			t.Fatalf("check for index %q: %v", index, err)
		}
		if count != 1 {
			t.Errorf("index %q count = %d, want 1", index, count)
		}
	}

	if _, err := database.Exec(`INSERT INTO users (discord_id) VALUES ('discord-user')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO wallets (user_id, address) VALUES (1, 'nano_account')`); err != nil {
		t.Fatalf("insert wallet: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO transactions (user_id, hash) VALUES (1, 'block-hash')`); err != nil {
		t.Fatalf("insert transaction: %v", err)
	}

	if database.Ping() != nil {
		t.Error("database was closed by Up()")
	}
}

func TestDownRollsBackLatestMigration(t *testing.T) {
	database := openTestDatabase(t)

	if err := Up(database); err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	if err := Down(database); err != nil {
		t.Fatalf("Down() error = %v", err)
	}

	for _, table := range []string{"users", "wallets", "transactions"} {
		var count int
		err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count)
		if err != nil {
			t.Fatalf("check for table %q: %v", table, err)
		}
		if count != 0 {
			t.Errorf("table %q count after rollback = %d, want 0", table, count)
		}
	}

	if database.Ping() != nil {
		t.Error("database was closed by Down()")
	}
}

func TestMigrationFunctionsRejectNilDatabase(t *testing.T) {
	if err := Up(nil); err == nil {
		t.Error("Up(nil) error = nil, want an error")
	}
	if err := Down(nil); err == nil {
		t.Error("Down(nil) error = nil, want an error")
	}
}

func openTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "migrations.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}
