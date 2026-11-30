package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/wrydcoin/backend/internal/api"
	"github.com/wrydcoin/backend/internal/config"
	"github.com/wrydcoin/backend/internal/db"
	"github.com/wrydcoin/backend/internal/logging"
)

// Application struct to hold dependencies
type Application struct {
	config     *config.Config
	logger     *logging.Logger
	db         *db.Connection
	router     *http.ServeMux
}

// NewApplication initializes the application with dependencies
func NewApplication() (*Application, error) {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("failed to load configuration: %w", err)
	}

	// Initialize logger
	logger, err := logging.NewLogger(cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize logger: %w", err)
	}

	// Initialize database connection
	dbConn, err := db.Connect(db.DatabaseConfig{DSN: cfg.Database.DSN})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	// Initialize API router
	router := api.SetupRoutes(dbConn, logger)

	return &Application{
		config:  cfg,
		logger:  logger,
		db:      dbConn,
		router:  router,
	}, nil
}

// Run starts the HTTP server
func (app *Application) Run() error {
	app.logger.Info("Starting WYRDCOIN server...")
	app.logger.Infof("Server configuration: %s:%d", app.config.Server.Addr, app.config.Server.Port)

	// Combine address and port
	addr := fmt.Sprintf("%s:%d", app.config.Server.Addr, app.config.Server.Port)

	app.logger.Info("Server listening on " + addr)

	// Create HTTP server
	server := &http.Server{
		Addr:    addr,
		Handler: app.router,
	}

	// Graceful shutdown setup
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// Start server in goroutine
	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	// Wait for interrupt signal
	<-quit
	app.logger.Info("Shutting down server...")

	// Server shutdown logic could be added here
	return nil
}

func main() {
	// Create application
	app, err := NewApplication()
	if err != nil {
		log.Fatalf("Failed to initialize application: %v", err)
	}

	// Run application
	if err := app.Run(); err != nil {
		log.Fatalf("Application failed: %v", err)
	}
}
