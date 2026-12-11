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

	for _, table := range []string{"users", "wallets", "transactions", "auth_sessions", "transfer_intents", "wallet_enrollment_challenges", "wallet_key_backups", "claim_intents", "wallet_preferences", "representative_change_intents", "schema_migrations"} {
		var count int
		err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count)
		if err != nil {
			t.Fatalf("check for table %q: %v", table, err)
		}
		if count != 1 {
			t.Errorf("table %q count = %d, want 1", table, count)
		}
	}

	for _, index := range []string{"idx_wallets_user_id", "idx_transactions_user_id", "idx_transactions_hash", "idx_auth_sessions_expires_at", "idx_representative_change_intents_user_expiry"} {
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
		t.Fatalf("Down() representative change intent migration error = %v", err)
	}
	assertTableAbsence(t, database, "representative_change_intents")
	if err := Down(database); err != nil {
		t.Fatalf("Down() wallet preference migration error = %v", err)
	}
	assertTableAbsence(t, database, "wallet_preferences")
	if err := Down(database); err != nil {
		t.Fatalf("Down() claim intent migration error = %v", err)
	}
	assertTableAbsence(t, database, "claim_intents")
	if err := Down(database); err != nil {
		t.Fatalf("Down() wallet enrollment migration error = %v", err)
	}
	assertTableAbsence(t, database, "wallet_enrollment_challenges")
	assertTableAbsence(t, database, "wallet_key_backups")
	if err := Down(database); err != nil {
		t.Fatalf("Down() transfer intent migration error = %v", err)
	}
	assertTableAbsence(t, database, "transfer_intents")
	if err := Down(database); err != nil {
		t.Fatalf("Down() auth session migration error = %v", err)
	}
	assertTableAbsence(t, database, "auth_sessions")
	for _, table := range []string{"users", "wallets", "transactions"} {
		assertTablePresence(t, database, table)
	}
	if err := Down(database); err != nil {
		t.Fatalf("Down() initial migration error = %v", err)
	}

	for _, table := range []string{"users", "wallets", "transactions", "auth_sessions", "transfer_intents"} {
		assertTableAbsence(t, database, table)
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

func assertTablePresence(t *testing.T, database *sql.DB, table string) {
	t.Helper()
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count); err != nil {
		t.Fatalf("check for table %q: %v", table, err)
	}
	if count != 1 {
		t.Errorf("table %q count = %d, want 1", table, count)
	}
}

func assertTableAbsence(t *testing.T, database *sql.DB, table string) {
	t.Helper()
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count); err != nil {
		t.Fatalf("check for table %q: %v", table, err)
	}
	if count != 0 {
		t.Errorf("table %q count = %d, want 0", table, count)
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
