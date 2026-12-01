package services

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/wrydcoin/backend/internal/db/migrations"
	"github.com/wrydcoin/backend/internal/db/repositories"
	"github.com/wrydcoin/backend/internal/models"
)

func newUserServiceTestService(t *testing.T) *UserService {
	t.Helper()
	database, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Up(database); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	userRepository, err := repositories.NewUserRepository(database)
	if err != nil {
		t.Fatalf("create user repository: %v", err)
	}
	service, err := NewUserService(userRepository)
	if err != nil {
		t.Fatalf("create user service: %v", err)
	}
	return service
}

func TestUserServiceCreateLookupAndUpdate(t *testing.T) {
	ctx := context.Background()
	service := newUserServiceTestService(t)

	created, err := service.CreateUserFromDiscord(ctx, models.DiscordUser{
		DiscordID: " discord-123 ", Username: "tester", Verified: true,
	})
	if err != nil {
		t.Fatalf("CreateUserFromDiscord() error = %v", err)
	}
	if created.ID <= 0 || created.DiscordID != "discord-123" || created.Email != "" || created.NanoAccount != "" {
		t.Errorf("CreateUserFromDiscord() = %#v, want persisted user with normalized Discord ID", created)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Errorf("created timestamps = (%v, %v), want non-zero", created.CreatedAt, created.UpdatedAt)
	}

	byID, err := service.GetUserByID(ctx, created.ID)
	if err != nil || byID.ID != created.ID {
		t.Errorf("GetUserByID() = %#v, %v; want ID %d, nil", byID, err, created.ID)
	}
	byDiscordID, err := service.GetUserByDiscordID(ctx, " discord-123 ")
	if err != nil || byDiscordID.ID != created.ID {
		t.Errorf("GetUserByDiscordID() = %#v, %v; want ID %d, nil", byDiscordID, err, created.ID)
	}

	duplicate, err := service.CreateUserFromDiscord(ctx, models.DiscordUser{DiscordID: "discord-123", Username: "new-name"})
	if err != nil || duplicate != created {
		t.Errorf("CreateUserFromDiscord(existing) = %#v, %v; want unchanged user %#v, nil", duplicate, err, created)
	}

	created.Email = "user@example.com"
	created.NanoAccount = "nano_account"
	updated, err := service.UpdateUser(ctx, created)
	if err != nil {
		t.Fatalf("UpdateUser() error = %v", err)
	}
	if updated.Email != created.Email || updated.NanoAccount != created.NanoAccount || updated.UpdatedAt.IsZero() {
		t.Errorf("UpdateUser() = %#v, want updated persisted fields", updated)
	}
}

func TestUserServicePropagatesNotFound(t *testing.T) {
	service := newUserServiceTestService(t)
	if _, err := service.GetUserByID(context.Background(), 123); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetUserByID(missing) error = %v, want sql.ErrNoRows", err)
	}
	if _, err := service.GetUserByDiscordID(context.Background(), "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetUserByDiscordID(missing) error = %v, want sql.ErrNoRows", err)
	}
}

func TestUserServiceRejectsInvalidInputAndDependencies(t *testing.T) {
	if _, err := NewUserService(nil); err == nil {
		t.Fatal("NewUserService(nil) error = nil, want error")
	}
	var service *UserService
	if _, err := service.GetUserByID(context.Background(), 1); err == nil {
		t.Error("nil service GetUserByID() error = nil, want error")
	}

	service = newUserServiceTestService(t)
	ctx := context.Background()
	if _, err := service.GetUserByID(ctx, 0); err == nil {
		t.Error("GetUserByID(invalid ID) error = nil, want error")
	}
	if _, err := service.GetUserByDiscordID(ctx, " "); err == nil {
		t.Error("GetUserByDiscordID(empty) error = nil, want error")
	}
	if _, err := service.CreateUserFromDiscord(ctx, models.DiscordUser{}); err == nil {
		t.Error("CreateUserFromDiscord(empty ID) error = nil, want error")
	}
	if _, err := service.UpdateUser(ctx, models.User{DiscordID: "discord"}); err == nil {
		t.Error("UpdateUser(invalid ID) error = nil, want error")
	}
	if _, err := service.UpdateUser(ctx, models.User{ID: 1}); err == nil {
		t.Error("UpdateUser(empty Discord ID) error = nil, want error")
	}
}
