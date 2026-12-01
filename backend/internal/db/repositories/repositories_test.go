package repositories

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/wyrdcoin/backend/internal/db/migrations"
	"github.com/wyrdcoin/backend/internal/models"
)

func newRepositoryTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "repositories.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	if _, err := database.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatalf("enable foreign keys: %v", err)
	}
	if err := migrations.Up(database); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return database
}

func TestUserRepositoryCRUDAndExists(t *testing.T) {
	ctx := context.Background()
	repository, err := NewUserRepository(newRepositoryTestDB(t))
	if err != nil {
		t.Fatalf("NewUserRepository() error = %v", err)
	}

	user := models.User{
		DiscordID:   "discord-123",
		Email:       " user@example.com ",
		NanoAccount: " nano_account ",
	}
	if err := repository.CreateUser(ctx, &user); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if user.ID <= 0 || user.DiscordID != "discord-123" || user.Email != "user@example.com" || user.NanoAccount != "nano_account" {
		t.Fatalf("CreateUser() populated user = %#v", user)
	}
	if user.CreatedAt.IsZero() || user.UpdatedAt.IsZero() {
		t.Errorf("CreateUser() timestamps = (%v, %v), want non-zero", user.CreatedAt, user.UpdatedAt)
	}

	byID, err := repository.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID() error = %v", err)
	}
	if byID != user {
		t.Errorf("GetUserByID() = %#v, want %#v", byID, user)
	}
	byDiscordID, err := repository.GetUserByDiscordID(ctx, " discord-123 ")
	if err != nil {
		t.Fatalf("GetUserByDiscordID() error = %v", err)
	}
	if byDiscordID.ID != user.ID {
		t.Errorf("GetUserByDiscordID() ID = %d, want %d", byDiscordID.ID, user.ID)
	}

	exists, err := repository.UserExistsByDiscordID(ctx, " discord-123 ")
	if err != nil || !exists {
		t.Errorf("UserExistsByDiscordID(existing) = %t, %v, want true, nil", exists, err)
	}
	exists, err = repository.UserExistsByDiscordID(ctx, "missing")
	if err != nil || exists {
		t.Errorf("UserExistsByDiscordID(missing) = %t, %v, want false, nil", exists, err)
	}

	beforeUpdate := user.UpdatedAt
	if _, err := repository.db.ExecContext(ctx, `UPDATE users SET updated_at = ? WHERE id = ?`, beforeUpdate.Add(-time.Hour), user.ID); err != nil {
		t.Fatalf("set predictable update timestamp: %v", err)
	}
	user.Email = "updated@example.com"
	user.NanoAccount = "nano_updated"
	if err := repository.UpdateUser(ctx, &user); err != nil {
		t.Fatalf("UpdateUser() error = %v", err)
	}
	if user.Email != "updated@example.com" || user.NanoAccount != "nano_updated" || !user.UpdatedAt.After(beforeUpdate.Add(-time.Hour)) {
		t.Errorf("UpdateUser() populated user = %#v", user)
	}
}

func TestUserRepositoryMissingAndInvalidInput(t *testing.T) {
	repository, err := NewUserRepository(newRepositoryTestDB(t))
	if err != nil {
		t.Fatalf("NewUserRepository() error = %v", err)
	}
	ctx := context.Background()

	if _, err := repository.GetUserByID(ctx, 999); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetUserByID(missing) error = %v, want sql.ErrNoRows", err)
	}
	if _, err := repository.GetUserByDiscordID(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetUserByDiscordID(missing) error = %v, want sql.ErrNoRows", err)
	}
	if err := repository.CreateUser(ctx, &models.User{}); err == nil {
		t.Error("CreateUser(empty) error = nil, want an error")
	}
	if err := repository.CreateUser(ctx, nil); err == nil {
		t.Error("CreateUser(nil) error = nil, want an error")
	}
	if err := repository.UpdateUser(ctx, &models.User{DiscordID: "discord"}); err == nil {
		t.Error("UpdateUser(invalid ID) error = nil, want an error")
	}
	if _, err := repository.GetUserByID(ctx, 0); err == nil {
		t.Error("GetUserByID(invalid ID) error = nil, want an error")
	}
	if _, err := repository.GetUserByDiscordID(ctx, " "); err == nil {
		t.Error("GetUserByDiscordID(empty) error = nil, want an error")
	}
}

func TestUserRepositoryRejectsDuplicateDiscordID(t *testing.T) {
	repository, err := NewUserRepository(newRepositoryTestDB(t))
	if err != nil {
		t.Fatalf("NewUserRepository() error = %v", err)
	}
	ctx := context.Background()
	if err := repository.CreateUser(ctx, &models.User{DiscordID: "discord-duplicate"}); err != nil {
		t.Fatalf("CreateUser(first) error = %v", err)
	}
	if err := repository.CreateUser(ctx, &models.User{DiscordID: "discord-duplicate"}); err == nil {
		t.Error("CreateUser(duplicate) error = nil, want unique constraint error")
	}
}

func TestTransactionRepositoryCRUDAndUserFiltering(t *testing.T) {
	ctx := context.Background()
	database := newRepositoryTestDB(t)
	users, err := NewUserRepository(database)
	if err != nil {
		t.Fatalf("NewUserRepository() error = %v", err)
	}
	firstUser := models.User{DiscordID: "first"}
	secondUser := models.User{DiscordID: "second"}
	if err := users.CreateUser(ctx, &firstUser); err != nil {
		t.Fatalf("CreateUser(first) error = %v", err)
	}
	if err := users.CreateUser(ctx, &secondUser); err != nil {
		t.Fatalf("CreateUser(second) error = %v", err)
	}

	repository, err := NewTransactionRepository(database)
	if err != nil {
		t.Fatalf("NewTransactionRepository() error = %v", err)
	}
	first := models.Transaction{UserID: firstUser.ID, Hash: " block-hash-1 "}
	second := models.Transaction{UserID: firstUser.ID, Hash: "block-hash-2"}
	other := models.Transaction{UserID: secondUser.ID, Hash: "block-hash-3"}
	for _, transaction := range []*models.Transaction{&first, &second, &other} {
		if err := repository.CreateTransaction(ctx, transaction); err != nil {
			t.Fatalf("CreateTransaction(%q) error = %v", transaction.Hash, err)
		}
	}
	if first.ID <= 0 || first.Hash != "block-hash-1" {
		t.Errorf("CreateTransaction() populated transaction = %#v", first)
	}

	got, err := repository.GetTransactionsByUser(ctx, firstUser.ID)
	if err != nil {
		t.Fatalf("GetTransactionsByUser() error = %v", err)
	}
	want := []models.Transaction{first, second}
	if len(got) != len(want) {
		t.Fatalf("GetTransactionsByUser() returned %d transactions, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("GetTransactionsByUser()[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}

	byID, err := repository.GetTransactionByID(ctx, second.ID)
	if err != nil || byID != second {
		t.Errorf("GetTransactionByID() = %#v, %v, want %#v, nil", byID, err, second)
	}
	byHash, err := repository.GetTransactionByHash(ctx, " block-hash-2 ")
	if err != nil || byHash != second {
		t.Errorf("GetTransactionByHash() = %#v, %v, want %#v, nil", byHash, err, second)
	}
}

func TestTransactionRepositoryEmptyMissingAndInvalidInput(t *testing.T) {
	repository, err := NewTransactionRepository(newRepositoryTestDB(t))
	if err != nil {
		t.Fatalf("NewTransactionRepository() error = %v", err)
	}
	ctx := context.Background()

	transactions, err := repository.GetTransactionsByUser(ctx, 1)
	if err != nil || transactions == nil || len(transactions) != 0 {
		t.Errorf("GetTransactionsByUser(empty) = %#v, %v, want empty non-nil slice, nil", transactions, err)
	}
	if _, err := repository.GetTransactionByID(ctx, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetTransactionByID(missing) error = %v, want sql.ErrNoRows", err)
	}
	if _, err := repository.GetTransactionByHash(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetTransactionByHash(missing) error = %v, want sql.ErrNoRows", err)
	}
	if err := repository.CreateTransaction(ctx, &models.Transaction{Hash: "no-user"}); err == nil {
		t.Error("CreateTransaction(invalid user) error = nil, want an error")
	}
	if err := repository.CreateTransaction(ctx, nil); err == nil {
		t.Error("CreateTransaction(nil) error = nil, want an error")
	}
	if _, err := repository.GetTransactionsByUser(ctx, 0); err == nil {
		t.Error("GetTransactionsByUser(invalid user ID) error = nil, want an error")
	}
	if _, err := repository.GetTransactionByID(ctx, 0); err == nil {
		t.Error("GetTransactionByID(invalid ID) error = nil, want an error")
	}
	if _, err := repository.GetTransactionByHash(ctx, " "); err == nil {
		t.Error("GetTransactionByHash(empty hash) error = nil, want an error")
	}
}

func TestTransactionRepositoryRejectsDuplicateHash(t *testing.T) {
	database := newRepositoryTestDB(t)
	users, err := NewUserRepository(database)
	if err != nil {
		t.Fatalf("NewUserRepository() error = %v", err)
	}
	user := models.User{DiscordID: "discord"}
	if err := users.CreateUser(context.Background(), &user); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	repository, err := NewTransactionRepository(database)
	if err != nil {
		t.Fatalf("NewTransactionRepository() error = %v", err)
	}
	if err := repository.CreateTransaction(context.Background(), &models.Transaction{UserID: user.ID, Hash: "duplicate-hash"}); err != nil {
		t.Fatalf("CreateTransaction(first) error = %v", err)
	}
	if err := repository.CreateTransaction(context.Background(), &models.Transaction{UserID: user.ID, Hash: "duplicate-hash"}); err == nil {
		t.Error("CreateTransaction(duplicate hash) error = nil, want unique constraint error")
	}
}

func TestRepositoryConstructorsRejectNilDatabase(t *testing.T) {
	if _, err := NewUserRepository(nil); err == nil {
		t.Error("NewUserRepository(nil) error = nil, want an error")
	}
	if _, err := NewTransactionRepository(nil); err == nil {
		t.Error("NewTransactionRepository(nil) error = nil, want an error")
	}
	var userRepository *UserRepository
	if _, err := userRepository.GetUserByID(context.Background(), 1); err == nil {
		t.Error("nil UserRepository.GetUserByID() error = nil, want an error")
	}
	var transactionRepository *TransactionRepository
	if _, err := transactionRepository.GetTransactionByID(context.Background(), 1); err == nil {
		t.Error("nil TransactionRepository.GetTransactionByID() error = nil, want an error")
	}
}
