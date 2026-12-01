package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestConnectOpensAndPingsSQLiteDatabase(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	connection, err := Connect(DatabaseConfig{DSN: dsn})
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer connection.Close()

	if got := connection.Database(); got != dsn {
		t.Errorf("Database() = %q, want %q", got, dsn)
	}
	if connection.DB() == nil {
		t.Fatal("DB() = nil, want an open database pool")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := connection.Ping(ctx); err != nil {
		t.Errorf("Ping() error = %v", err)
	}

	var result int
	if err := connection.DB().QueryRowContext(ctx, "SELECT 1").Scan(&result); err != nil {
		t.Fatalf("query SQLite database: %v", err)
	}
	if result != 1 {
		t.Errorf("SELECT 1 = %d, want 1", result)
	}
}

func TestConnectRejectsEmptyDSN(t *testing.T) {
	if connection, err := Connect(DatabaseConfig{}); err == nil {
		_ = connection.Close()
		t.Fatal("Connect() error = nil, want an error")
	}
}

func TestConnectRejectsUnusableDatabase(t *testing.T) {
	_, err := Connect(DatabaseConfig{DSN: filepath.Join(t.TempDir(), "missing", "test.db")})
	if err == nil {
		t.Fatal("Connect() error = nil, want a connection error")
	}
}

func TestConnectConfiguresConnectionPool(t *testing.T) {
	connection, err := Connect(DatabaseConfig{
		DSN:             filepath.Join(t.TempDir(), "pool.db"),
		MaxOpenConns:    4,
		MaxIdleConns:    8,
		ConnMaxLifetime: 2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer connection.Close()

	stats := connection.DB().Stats()
	if stats.MaxOpenConnections != 4 {
		t.Errorf("MaxOpenConnections = %d, want 4", stats.MaxOpenConnections)
	}
}

func TestConnectionCloseIsSafeForNilConnection(t *testing.T) {
	var connection *Connection
	if err := connection.Close(); err != nil {
		t.Errorf("Close() on nil connection error = %v", err)
	}
}
