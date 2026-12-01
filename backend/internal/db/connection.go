// Package db provides database connection management for the WYRDCOIN backend.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const (
	defaultMaxOpenConns = 1
	defaultMaxIdleConns = 1
	defaultConnLifetime = 5 * time.Minute
)

// Connection wraps a configured SQL database connection pool.
type Connection struct {
	database *sql.DB
	dsn      string
}

// DatabaseConfig holds database connection settings.
type DatabaseConfig struct {
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// Connect opens and verifies a SQLite database connection.
func Connect(cfg DatabaseConfig) (*Connection, error) {
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		return nil, fmt.Errorf("database DSN is required")
	}

	maxOpenConns := cfg.MaxOpenConns
	if maxOpenConns <= 0 {
		maxOpenConns = defaultMaxOpenConns
	}
	maxIdleConns := cfg.MaxIdleConns
	if maxIdleConns <= 0 {
		maxIdleConns = defaultMaxIdleConns
	}
	if maxIdleConns > maxOpenConns {
		maxIdleConns = maxOpenConns
	}
	connMaxLifetime := cfg.ConnMaxLifetime
	if connMaxLifetime <= 0 {
		connMaxLifetime = defaultConnLifetime
	}

	database, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}

	database.SetMaxOpenConns(maxOpenConns)
	database.SetMaxIdleConns(maxIdleConns)
	database.SetConnMaxLifetime(connMaxLifetime)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := database.PingContext(ctx); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("connect to SQLite database: %w", err)
	}

	return &Connection{database: database, dsn: dsn}, nil
}

// DB returns the underlying database pool for queries and transactions.
func (c *Connection) DB() *sql.DB {
	if c == nil {
		return nil
	}
	return c.database
}

// Database returns the database connection string.
func (c *Connection) Database() string {
	if c == nil {
		return ""
	}
	return c.dsn
}

// Ping verifies that the database is reachable.
func (c *Connection) Ping(ctx context.Context) error {
	if c == nil || c.database == nil {
		return fmt.Errorf("database connection is not initialized")
	}
	if err := c.database.PingContext(ctx); err != nil {
		return fmt.Errorf("ping SQLite database: %w", err)
	}
	return nil
}

// Close releases the database connection pool.
func (c *Connection) Close() error {
	if c == nil || c.database == nil {
		return nil
	}
	if err := c.database.Close(); err != nil {
		return fmt.Errorf("close SQLite database: %w", err)
	}
	return nil
}
