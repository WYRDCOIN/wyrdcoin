// Package services contains business logic.
package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/wrydcoin/backend/internal/db/repositories"
	"github.com/wrydcoin/backend/internal/models"
)

// UserStore is the persistence interface required by UserService.
type UserStore interface {
	GetUserByID(ctx context.Context, id int64) (models.User, error)
	GetUserByDiscordID(ctx context.Context, discordID string) (models.User, error)
	CreateUser(ctx context.Context, user *models.User) error
	UpdateUser(ctx context.Context, user *models.User) error
}

// UserService provides user lookup and management operations.
type UserService struct {
	users UserStore
}

// NewUserService constructs a user service backed by a repository.
func NewUserService(users UserStore) (*UserService, error) {
	if users == nil {
		return nil, fmt.Errorf("user repository is required")
	}
	return &UserService{users: users}, nil
}

// GetUserByID returns a user by its database ID.
func (s *UserService) GetUserByID(ctx context.Context, id int64) (models.User, error) {
	if err := s.validate(); err != nil {
		return models.User{}, err
	}
	if id <= 0 {
		return models.User{}, fmt.Errorf("user ID must be positive")
	}
	user, err := s.users.GetUserByID(ctx, id)
	if err != nil {
		return models.User{}, fmt.Errorf("get user by ID: %w", err)
	}
	return user, nil
}

// GetUserByDiscordID returns a user by its Discord account ID.
func (s *UserService) GetUserByDiscordID(ctx context.Context, discordID string) (models.User, error) {
	if err := s.validate(); err != nil {
		return models.User{}, err
	}
	discordID = strings.TrimSpace(discordID)
	if discordID == "" {
		return models.User{}, fmt.Errorf("Discord ID is required")
	}
	user, err := s.users.GetUserByDiscordID(ctx, discordID)
	if err != nil {
		return models.User{}, fmt.Errorf("get user by Discord ID: %w", err)
	}
	return user, nil
}

// CreateUserFromDiscord creates an application user from a Discord profile. An
// existing user is returned unchanged; Discord OAuth profile fields not present
// in the application user schema are not persisted.
func (s *UserService) CreateUserFromDiscord(ctx context.Context, discordUser models.DiscordUser) (models.User, error) {
	if err := s.validate(); err != nil {
		return models.User{}, err
	}
	discordID := strings.TrimSpace(discordUser.DiscordID)
	if discordID == "" {
		return models.User{}, fmt.Errorf("Discord ID is required")
	}

	user, err := s.users.GetUserByDiscordID(ctx, discordID)
	if err == nil {
		return user, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return models.User{}, fmt.Errorf("find user by Discord ID: %w", err)
	}

	user = models.User{DiscordID: discordID}
	if err := s.users.CreateUser(ctx, &user); err != nil {
		return models.User{}, fmt.Errorf("create user from Discord profile: %w", err)
	}
	return user, nil
}

// UpdateUser persists changes to a user and returns the updated record.
func (s *UserService) UpdateUser(ctx context.Context, user models.User) (models.User, error) {
	if err := s.validate(); err != nil {
		return models.User{}, err
	}
	if user.ID <= 0 {
		return models.User{}, fmt.Errorf("user ID must be positive")
	}
	if strings.TrimSpace(user.DiscordID) == "" {
		return models.User{}, fmt.Errorf("Discord ID is required")
	}
	if err := s.users.UpdateUser(ctx, &user); err != nil {
		return models.User{}, fmt.Errorf("update user: %w", err)
	}
	return user, nil
}

func (s *UserService) validate() error {
	if s == nil || s.users == nil {
		return fmt.Errorf("user service is not initialized")
	}
	return nil
}

var _ UserStore = (*repositories.UserRepository)(nil)
