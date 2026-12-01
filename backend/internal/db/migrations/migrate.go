// Package migrations provides schema migration support for SQLite databases.
package migrations

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/mattn/go-sqlite3"
)

//go:embed *.sql
var migrationFiles embed.FS

// Up applies all pending migrations to database.
func Up(database *sql.DB) error {
	return run(database, func(migrator *migrate.Migrate) error {
		return migrator.Up()
	}, "apply")
}

// Down rolls back the most recently applied migration.
func Down(database *sql.DB) error {
	return run(database, func(migrator *migrate.Migrate) error {
		return migrator.Steps(-1)
	}, "roll back")
}

func run(database *sql.DB, operation func(*migrate.Migrate) error, description string) error {
	if database == nil {
		return fmt.Errorf("database is required")
	}

	migrationFS, err := migrationFS()
	if err != nil {
		return err
	}
	source, err := iofs.New(migrationFS, ".")
	if err != nil {
		return fmt.Errorf("create migration source: %w", err)
	}
	defer source.Close()

	driverDatabase, err := openMigrationDatabase(database)
	if err != nil {
		return err
	}
	defer driverDatabase.Close()

	driver, err := sqlite3.WithInstance(driverDatabase, &sqlite3.Config{})
	if err != nil {
		return fmt.Errorf("create SQLite migration driver: %w", err)
	}
	migrator, err := migrate.NewWithInstance("iofs", source, "sqlite3", driver)
	if err != nil {
		_ = driver.Close()
		return fmt.Errorf("create migrator: %w", err)
	}

	operationErr := operation(migrator)
	closeSourceErr, _ := migrator.Close()
	if operationErr != nil && operationErr != migrate.ErrNoChange {
		return fmt.Errorf("%s database migrations: %w", description, operationErr)
	}
	if closeSourceErr != nil {
		return fmt.Errorf("close migration source: %w", closeSourceErr)
	}
	return nil
}

func openMigrationDatabase(database *sql.DB) (*sql.DB, error) {
	var databaseName, dataSourceName string
	if err := database.QueryRow(`PRAGMA database_list`).Scan(new(int), &databaseName, &dataSourceName); err != nil {
		return nil, fmt.Errorf("inspect SQLite database for migrations: %w", err)
	}
	if dataSourceName == "" {
		return nil, fmt.Errorf("SQLite database must use a file-backed DSN for migrations")
	}

	migrationDatabase, err := sql.Open("sqlite3", dataSourceName)
	if err != nil {
		return nil, fmt.Errorf("open SQLite database for migrations: %w", err)
	}
	migrationDatabase.SetMaxOpenConns(1)
	if _, err := migrationDatabase.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		_ = migrationDatabase.Close()
		return nil, fmt.Errorf("enable SQLite foreign keys for migrations: %w", err)
	}
	return migrationDatabase, nil
}

func migrationFS() (fs.FS, error) {
	return fs.Sub(migrationFiles, ".")
}
