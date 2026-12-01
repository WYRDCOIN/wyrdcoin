package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/wyrdcoin/backend/internal/models"
)

func TestNewServiceInitializesMigrationsAndRepositories(t *testing.T) {
	service, err := NewService(DatabaseConfig{DSN: filepath.Join(t.TempDir(), "service.db")})
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	if service.Connection() == nil {
		t.Fatal("Connection() = nil, want initialized connection")
	}
	if service.Users() == nil {
		t.Fatal("Users() = nil, want initialized user repository")
	}
	if service.Transactions() == nil {
		t.Fatal("Transactions() = nil, want initialized transaction repository")
	}
	if err := service.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}

	user := models.User{DiscordID: "service-user"}
	if err := service.Users().CreateUser(context.Background(), &user); err != nil {
		t.Fatalf("Users().CreateUser() error = %v", err)
	}
	transaction := models.Transaction{UserID: user.ID, Hash: "service-transaction"}
	if err := service.Transactions().CreateTransaction(context.Background(), &transaction); err != nil {
		t.Fatalf("Transactions().CreateTransaction() error = %v", err)
	}
}

func TestNewServicePropagatesConnectionErrors(t *testing.T) {
	if service, err := NewService(DatabaseConfig{}); err == nil {
		_ = service.Close()
		t.Fatal("NewService(empty config) error = nil, want an error")
	}
}

func TestNewServiceWithConnectionValidatesConnection(t *testing.T) {
	if service, err := NewServiceWithConnection(nil); err == nil {
		_ = service.Close()
		t.Fatal("NewServiceWithConnection(nil) error = nil, want an error")
	}
	if service, err := NewServiceWithConnection(&Connection{}); err == nil {
		_ = service.Close()
		t.Fatal("NewServiceWithConnection(uninitialized) error = nil, want an error")
	}
}

func TestNewServiceWithConnectionPropagatesMigrationErrorsAndClosesInNewService(t *testing.T) {
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "missing", "service.db"))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	connection := &Connection{database: database}
	if _, err := NewServiceWithConnection(connection); err == nil {
		t.Fatal("NewServiceWithConnection(unusable database) error = nil, want an error")
	}
	if err := connection.Close(); err != nil {
		t.Fatalf("Close() after migration error = %v", err)
	}

	_, err = NewService(DatabaseConfig{DSN: filepath.Join(t.TempDir(), "missing", "service.db")})
	if err == nil {
		t.Fatal("NewService(unusable database) error = nil, want an error")
	}
	if !errors.Is(err, sql.ErrConnDone) && err.Error() == "" {
		t.Errorf("NewService(unusable database) error = %v, want a wrapped initialization error", err)
	}
}

func TestNilServiceMethods(t *testing.T) {
	var service *Service
	if service.Connection() != nil || service.Users() != nil || service.Transactions() != nil {
		t.Error("nil service accessors should return nil")
	}
	if err := service.Ping(context.Background()); err == nil {
		t.Error("nil service Ping() error = nil, want an error")
	}
	if err := service.Close(); err != nil {
		t.Errorf("nil service Close() error = %v, want nil", err)
	}
}
