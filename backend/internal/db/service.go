// Package db provides database connection management and dependency wiring.
package db

import (
	"context"
	"fmt"

	"github.com/wrydcoin/backend/internal/db/migrations"
	"github.com/wrydcoin/backend/internal/db/repositories"
)

// Service owns a database connection and the repositories backed by it.
type Service struct {
	connection   *Connection
	users        *repositories.UserRepository
	transactions *repositories.TransactionRepository
}

// NewService connects to the database, applies pending migrations, and builds
// the repositories used by application services.
func NewService(cfg DatabaseConfig) (*Service, error) {
	connection, err := Connect(cfg)
	if err != nil {
		return nil, fmt.Errorf("initialize database service: %w", err)
	}

	service, err := NewServiceWithConnection(connection)
	if err != nil {
		_ = connection.Close()
		return nil, fmt.Errorf("initialize database service: %w", err)
	}
	return service, nil
}

// NewServiceWithConnection builds repositories and runs migrations for an
// existing connection. The service takes ownership of connection on success.
func NewServiceWithConnection(connection *Connection) (*Service, error) {
	if connection == nil || connection.DB() == nil {
		return nil, fmt.Errorf("database connection is required")
	}
	if err := migrations.Up(connection.DB()); err != nil {
		return nil, fmt.Errorf("run database migrations: %w", err)
	}

	users, err := repositories.NewUserRepository(connection.DB())
	if err != nil {
		return nil, fmt.Errorf("initialize user repository: %w", err)
	}
	transactions, err := repositories.NewTransactionRepository(connection.DB())
	if err != nil {
		return nil, fmt.Errorf("initialize transaction repository: %w", err)
	}

	return &Service{
		connection:   connection,
		users:        users,
		transactions: transactions,
	}, nil
}

// Connection returns the managed connection.
func (s *Service) Connection() *Connection {
	if s == nil {
		return nil
	}
	return s.connection
}

// Users returns the user repository.
func (s *Service) Users() *repositories.UserRepository {
	if s == nil {
		return nil
	}
	return s.users
}

// Transactions returns the transaction repository.
func (s *Service) Transactions() *repositories.TransactionRepository {
	if s == nil {
		return nil
	}
	return s.transactions
}

// Ping verifies the managed database is reachable.
func (s *Service) Ping(ctx context.Context) error {
	if s == nil || s.connection == nil {
		return fmt.Errorf("database service is not initialized")
	}
	if err := s.connection.Ping(ctx); err != nil {
		return fmt.Errorf("database service health check: %w", err)
	}
	return nil
}

// Close releases the managed database connection pool.
func (s *Service) Close() error {
	if s == nil || s.connection == nil {
		return nil
	}
	if err := s.connection.Close(); err != nil {
		return fmt.Errorf("close database service: %w", err)
	}
	return nil
}
