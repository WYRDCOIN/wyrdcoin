package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/wyrdcoin/backend/handlers"
	"github.com/wyrdcoin/backend/internal/api"
	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/config"
	"github.com/wyrdcoin/backend/internal/db"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/liveupdates"
	"github.com/wyrdcoin/backend/internal/logging"
	"github.com/wyrdcoin/backend/internal/services"
	"github.com/wyrdcoin/backend/middleware"
)

// Application holds the server dependencies and owns their lifecycle.
type Application struct {
	config *config.Config
	logger *logging.Logger
	db     *db.Service
	nano   *blockchain.Service
	live   *liveupdates.Service
	router http.Handler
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

	app := &Application{config: cfg, logger: logger}
	defer func() {
		if app.router == nil {
			closeApplication(app)
		}
	}()

	logger.Debug("configuration loaded: env=%s server=%s:%d log_level=%s",
		cfg.App.Environment, cfg.Server.Host, cfg.Server.Port, cfg.Logging.Level)

	app.db, err = db.NewService(db.DatabaseConfig{DSN: cfg.Database.DSN})
	if err != nil {
		return nil, apperrors.Wrap("failed to initialize database", http.StatusServiceUnavailable, err)
	}
	app.nano, err = blockchain.NewService(cfg.Nano.RPCURL)
	if err != nil {
		return nil, apperrors.Wrap("failed to initialize Nano RPC client", http.StatusInternalServerError, err)
	}
	users, transactions, nano := app.db.Users(), app.db.Transactions(), app.nano.Client()
	userService, err := services.NewUserService(users)
	if err != nil {
		return nil, apperrors.Wrap("failed to initialize user service", http.StatusInternalServerError, err)
	}
	walletService, err := services.NewWalletService(users, transactions, nano)
	if err != nil {
		return nil, apperrors.Wrap("failed to initialize wallet service", http.StatusInternalServerError, err)
	}
	transferService, err := services.NewTransferService(users, transactions, nano)
	if err != nil {
		return nil, apperrors.Wrap("failed to initialize transfer service", http.StatusInternalServerError, err)
	}
	if err := transferService.SetDefaultRepresentative(cfg.Nano.DefaultRepresentative); err != nil {
		return nil, apperrors.Wrap("invalid default representative", http.StatusInternalServerError, err)
	}
	sessions, err := auth.NewSQLiteSessionStore(app.db.Connection().DB())
	if err != nil {
		return nil, apperrors.Wrap("failed to initialize auth sessions", http.StatusInternalServerError, err)
	}
	var authHandler *handlers.AuthHandler
	if cfg.Discord.ClientID != "" {
		oauthService, err := auth.NewOAuthService(*cfg)
		if err != nil {
			return nil, apperrors.Wrap("failed to initialize Discord OAuth", http.StatusInternalServerError, err)
		}
		authHandler = handlers.NewAuthHandler(oauthService, sessions, userService)
		authHandler.SecureCookie = strings.HasPrefix(cfg.Discord.RedirectURI, "https://")
	}
	enrollment := &handlers.EnrollmentHandler{Enrollment: services.NewWalletEnrollment(app.db.Connection().DB())}
	app.live = liveupdates.NewService(walletService, transferService)
	transferService.SetLiveNotifier(app.live)
	transferHandler := handlers.NewTransferHandler(transferService)
	transferHandler.SendRequests = services.NewSendRequestTracker()
	mux := api.SetupRoutesWithLiveUpdates(authHandler, handlers.NewWalletHandler(walletService),
		transferHandler, enrollment, app.live, sessions, users)
	mux.Handle("/health", handlers.NewHealthHandler(app.db.Ping, app.nano.HealthCheck))
	app.router = middleware.LogRequests(logger, mux)
	return app, nil
}

// Close releases the resources held by the application.
func (app *Application) Close() error {
	if app == nil {
		return nil
	}

	return errors.Join(app.live.Close(), app.nano.Close(), app.db.Close(), app.logger.Close())
}

// Run starts the HTTP server and drains active requests on shutdown.
func (app *Application) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	addr := net.JoinHostPort(app.config.Server.Host, strconv.Itoa(app.config.Server.Port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return apperrors.Wrap("server failed to listen", http.StatusServiceUnavailable, err)
	}
	server := &http.Server{Handler: app.router, ReadHeaderTimeout: 5 * time.Second}
	go app.live.Run(ctx)
	app.logger.Info("Server listening on %s", listener.Addr())
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return apperrors.Wrap("server failed", http.StatusServiceUnavailable, err)
		}
	case <-ctx.Done():
		stop() // restore default behavior for a second signal
		app.logger.Info("Shutting down server...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return apperrors.Wrap("server shutdown failed", http.StatusServiceUnavailable, errors.Join(err, server.Close()))
		}
	}
	return nil
}

func main() { os.Exit(run()) }

func run() int {
	app, err := NewApplication()
	if err != nil {
		log.Printf("Failed to initialize application: %v", err)
		return 1
	}
	defer closeApplication(app)

	if err := app.Run(); err != nil {
		app.logger.Error("Application failed: %v (cause: %v)", err, errors.Unwrap(err))
		return 1
	}
	return 0
}

// closeApplication releases resources and reports any failure it could not
// swallow. It runs before os.Exit paths are taken, so log files are flushed
// and closed.
func closeApplication(app *Application) {
	if err := app.Close(); err != nil {
		log.Printf("Failed to release application resources: %v", err)
	}
}
