package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/wyrdcoin/backend/handlers"
	"github.com/wyrdcoin/backend/internal/api"
	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/config"
	"github.com/wyrdcoin/backend/internal/db"
	"github.com/wyrdcoin/backend/internal/db/repositories"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/logging"
	"github.com/wyrdcoin/backend/internal/services"
)

// Application struct to hold dependencies
type Application struct {
	config *config.Config
	logger *logging.Logger
	db     *db.Connection
	router *http.ServeMux
}

// newLogger builds the application logger from configuration, honouring the
// configured level plus the console and file output options.
func newLogger(cfg *config.Config) (*logging.Logger, error) {
	level, err := logging.ParseLevel(cfg.Logging.Level)
	if err != nil {
		return nil, fmt.Errorf("invalid log level: %w", err)
	}

	return logging.New(logging.Config{
		Level:   level,
		Console: cfg.Logging.Console,
		File:    cfg.Logging.File,
	})
}

// NewApplication initializes the application with dependencies
func NewApplication() (*Application, error) {
	// Load configuration
	cfg, err := config.LoadConfig()
	if err != nil {
		return nil, apperrors.Wrap("failed to load configuration", http.StatusInternalServerError, err)
	}

	// Initialize logger
	logger, err := newLogger(cfg)
	if err != nil {
		return nil, apperrors.Wrap("failed to initialize logger", http.StatusInternalServerError, err)
	}

	// Any failure after this point must still release the log file.
	success := false
	defer func() {
		if !success {
			if closeErr := logger.Close(); closeErr != nil {
				logger.Warn("failed to close logger: %v", closeErr)
			}
		}
	}()

	logger.Debug("configuration loaded: env=%s server=%s:%d log_level=%s",
		cfg.App.Environment, cfg.Server.Host, cfg.Server.Port, cfg.Logging.Level)

	// Initialize database connection
	dbConn, err := db.Connect(db.DatabaseConfig{DSN: cfg.Database.DSN})
	if err != nil {
		return nil, apperrors.Wrap("failed to connect to database", http.StatusServiceUnavailable, err)
	}

	success = true

	// Initialize API router
	userRepository, err := repositories.NewUserRepository(dbConn.DB())
	if err != nil {
		_ = dbConn.Close()
		return nil, apperrors.Wrap("failed to initialize user repository", http.StatusInternalServerError, err)
	}
	nanoClient, err := blockchain.NewClient(cfg.Nano.RPCURL)
	if err != nil {
		_ = dbConn.Close()
		return nil, apperrors.Wrap("failed to initialize Nano RPC client", http.StatusInternalServerError, err)
	}
	userService, err := services.NewUserService(userRepository)
	if err != nil {
		_ = dbConn.Close()
		return nil, apperrors.Wrap("failed to initialize user service", http.StatusInternalServerError, err)
	}
	transactionRepository, err := repositories.NewTransactionRepository(dbConn.DB())
	if err != nil {
		_ = dbConn.Close()
		return nil, apperrors.Wrap("failed to initialize transaction repository", http.StatusInternalServerError, err)
	}
	walletService, err := services.NewWalletService(userRepository, transactionRepository, nanoClient)
	if err != nil {
		_ = dbConn.Close()
		return nil, apperrors.Wrap("failed to initialize wallet service", http.StatusInternalServerError, err)
	}
	walletHandler := handlers.NewWalletHandler(walletService)
	var authHandler *handlers.AuthHandler
	var sessionStore auth.SessionStore
	if cfg.Discord.ClientID != "" {
		oauthService, err := auth.NewOAuthService(*cfg)
		if err != nil {
			_ = dbConn.Close()
			return nil, apperrors.Wrap("failed to initialize Discord OAuth", http.StatusInternalServerError, err)
		}
		sessionStore, err = auth.NewSQLiteSessionStore(dbConn.DB())
		if err != nil {
			_ = dbConn.Close()
			return nil, apperrors.Wrap("failed to initialize auth sessions", http.StatusInternalServerError, err)
		}
		authHandler = handlers.NewAuthHandler(oauthService, sessionStore, userService)
	}
	router := api.SetupRoutesWithWallet(authHandler, walletHandler, sessionStore, userRepository)

	return &Application{
		config: cfg,
		logger: logger,
		db:     dbConn,
		router: router,
	}, nil
}

// Close releases the resources held by the application.
func (app *Application) Close() error {
	if app == nil {
		return nil
	}

	return app.logger.Close()
}

// Run starts the HTTP server
func (app *Application) Run() error {
	app.logger.Info("Starting WYRDCOIN server...")
	app.logger.Infof("Server configuration: %s:%d", app.config.Server.Host, app.config.Server.Port)

	// Combine address and port
	addr := fmt.Sprintf("%s:%d", app.config.Server.Host, app.config.Server.Port)

	app.logger.Infof("Server listening on %s", addr)

	// Create HTTP server
	server := &http.Server{
		Addr:    addr,
		Handler: app.router,
	}

	// Graceful shutdown setup
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// Start server in goroutine
	serveErr := make(chan error, 1)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	// Wait for an interrupt signal or a server failure
	select {
	case err := <-serveErr:
		if err != nil {
			app.logger.Error("Server stopped: %v", err)
			return apperrors.Wrap("server failed", http.StatusServiceUnavailable, err)
		}
	case sig := <-quit:
		app.logger.Info("Received signal %s, shutting down server...", sig)
	}

	app.logger.Info("Shutting down server...")

	// Server shutdown logic could be added here (see step 8.1)
	return nil
}

func main() {
	// Create application
	app, err := NewApplication()
	if err != nil {
		log.Fatalf("Failed to initialize application: %v", err)
	}
	defer closeApplication(app)

	// Run application
	if err := app.Run(); err != nil {
		app.logger.Error("Application failed: %v", err)
		os.Exit(1)
	}
}

// closeApplication releases resources and reports any failure it could not
// swallow. It runs before os.Exit paths are taken, so log files are flushed
// and closed.
func closeApplication(app *Application) {
	if err := app.Close(); err != nil {
		log.Printf("Failed to release application resources: %v", err)
	}
}
