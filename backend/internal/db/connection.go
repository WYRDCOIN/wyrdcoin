package db

import "fmt"

// Connection represents a database connection
type Connection struct {
	database string
}

// Connect creates a new database connection
func Connect(cfg DatabaseConfig) (*Connection, error) {
	if cfg.DSN == "" {
		return nil, fmt.Errorf("database DSN is required")
	}
	return &Connection{database: cfg.DSN}, nil
}

// DatabaseConfig holds database settings
type DatabaseConfig struct {
	DSN string
}

// Database returns the database connection string
func (c *Connection) Database() string {
	return c.database
}
