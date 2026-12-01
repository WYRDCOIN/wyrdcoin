// Package repositories contains database repositories for persisted models.
package repositories

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/wyrdcoin/backend/internal/models"
)

// UserRepository provides persistence operations for users.
type UserRepository struct {
	db *sql.DB
}

// NewUserRepository creates a user repository backed by database.
func NewUserRepository(database *sql.DB) (*UserRepository, error) {
	if database == nil {
		return nil, fmt.Errorf("database is required")
	}
	return &UserRepository{db: database}, nil
}

// GetUserByID returns the user with the given ID, or sql.ErrNoRows if absent.
func (r *UserRepository) GetUserByID(ctx context.Context, id int64) (models.User, error) {
	if err := r.validate(); err != nil {
		return models.User{}, err
	}
	if id <= 0 {
		return models.User{}, fmt.Errorf("user ID must be positive")
	}

	return scanUser(r.db.QueryRowContext(ctx, `
		SELECT id, discord_id, email, nano_account, created_at, updated_at
		FROM users WHERE id = ?`, id))
}

// GetUserByDiscordID returns the user linked to discordID, or sql.ErrNoRows if absent.
func (r *UserRepository) GetUserByDiscordID(ctx context.Context, discordID string) (models.User, error) {
	if err := r.validate(); err != nil {
		return models.User{}, err
	}
	discordID = strings.TrimSpace(discordID)
	if discordID == "" {
		return models.User{}, fmt.Errorf("Discord ID is required")
	}

	return scanUser(r.db.QueryRowContext(ctx, `
		SELECT id, discord_id, email, nano_account, created_at, updated_at
		FROM users WHERE discord_id = ?`, discordID))
}

// CreateUser inserts a user and populates its generated ID and timestamps.
func (r *UserRepository) CreateUser(ctx context.Context, user *models.User) error {
	if err := r.validate(); err != nil {
		return err
	}
	if user == nil {
		return fmt.Errorf("user is required")
	}
	discordID := strings.TrimSpace(user.DiscordID)
	if discordID == "" {
		return fmt.Errorf("Discord ID is required")
	}

	result, err := r.db.ExecContext(ctx, `
		INSERT INTO users (discord_id, email, nano_account) VALUES (?, ?, ?)`,
		discordID, strings.TrimSpace(user.Email), strings.TrimSpace(user.NanoAccount))
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get created user ID: %w", err)
	}
	created, err := r.GetUserByID(ctx, id)
	if err != nil {
		return fmt.Errorf("load created user: %w", err)
	}
	*user = created
	return nil
}

// UpdateUser updates the mutable fields of an existing user.
func (r *UserRepository) UpdateUser(ctx context.Context, user *models.User) error {
	if err := r.validate(); err != nil {
		return err
	}
	if user == nil {
		return fmt.Errorf("user is required")
	}
	if user.ID <= 0 {
		return fmt.Errorf("user ID must be positive")
	}
	discordID := strings.TrimSpace(user.DiscordID)
	if discordID == "" {
		return fmt.Errorf("Discord ID is required")
	}

	if _, err := r.db.ExecContext(ctx, `
		UPDATE users SET discord_id = ?, email = ?, nano_account = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`, discordID, strings.TrimSpace(user.Email), strings.TrimSpace(user.NanoAccount), user.ID); err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	updated, err := r.GetUserByID(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("load updated user: %w", err)
	}
	*user = updated
	return nil
}

// UserExistsByDiscordID reports whether a user is linked to discordID.
func (r *UserRepository) UserExistsByDiscordID(ctx context.Context, discordID string) (bool, error) {
	if err := r.validate(); err != nil {
		return false, err
	}
	discordID = strings.TrimSpace(discordID)
	if discordID == "" {
		return false, fmt.Errorf("Discord ID is required")
	}

	var exists bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE discord_id = ?)`, discordID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check user existence: %w", err)
	}
	return exists, nil
}

// DB exposes the underlying database for transaction-scoped service storage.
func (r *UserRepository) DB() *sql.DB {
	if r == nil {
		return nil
	}
	return r.db
}

func (r *UserRepository) validate() error {
	if r == nil || r.db == nil {
		return fmt.Errorf("user repository is not initialized")
	}
	return nil
}

func scanUser(row *sql.Row) (models.User, error) {
	var user models.User
	var createdAt, updatedAt string
	if err := row.Scan(&user.ID, &user.DiscordID, &user.Email, &user.NanoAccount, &createdAt, &updatedAt); err != nil {
		return models.User{}, err
	}
	var err error
	user.CreatedAt, err = parseTimestamp(createdAt)
	if err != nil {
		return models.User{}, fmt.Errorf("parse user creation time: %w", err)
	}
	user.UpdatedAt, err = parseTimestamp(updatedAt)
	if err != nil {
		return models.User{}, fmt.Errorf("parse user update time: %w", err)
	}
	return user, nil
}

func parseTimestamp(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}
