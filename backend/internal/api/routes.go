package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/wyrdcoin/backend/handlers"
	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/db"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
	"github.com/wyrdcoin/backend/internal/logging"
	"github.com/wyrdcoin/backend/internal/services"
	"github.com/wyrdcoin/backend/middleware"
)

// SetupRoutes sets up the HTTP routes.
func SetupRoutes(_ *db.Connection, _ *logging.Logger) *http.ServeMux {
	return SetupRoutesWithAuth(nil)
}

// SetupRoutesWithAuth registers the auth endpoints and protected API prefix using
// the supplied handler. Passing nil leaves auth endpoints unavailable rather than
// exposing unconfigured flows.
func SetupRoutesWithAuth(authHandler *handlers.AuthHandler) *http.ServeMux {
	return SetupRoutesWithWallet(authHandler, nil, nil)
}

// WalletUserResolver finds the persistent user associated with a Discord session.
type WalletUserResolver interface {
	services.UserStore
}

// SetupRoutesWithWallet registers auth routes and authenticated wallet endpoints.
func SetupRoutesWithWallet(authHandler *handlers.AuthHandler, walletHandler *handlers.WalletHandler, sessions auth.SessionStore, userLookup ...WalletUserResolver) *http.ServeMux {
	return SetupRoutesWithTransfers(authHandler, walletHandler, nil, sessions, userLookup...)
}

// SetupRoutesWithTransfers registers auth, wallet, and transfer endpoints using
// shared session and user resolution dependencies.
func SetupRoutesWithTransfers(authHandler *handlers.AuthHandler, walletHandler *handlers.WalletHandler, transferHandler *handlers.TransferHandler, sessions auth.SessionStore, userLookup ...WalletUserResolver) *http.ServeMux {
	return SetupRoutesWithEnrollment(authHandler, walletHandler, transferHandler, nil, sessions, userLookup...)
}

// SetupRoutesWithEnrollment adds the wallet account enrollment API.
func SetupRoutesWithEnrollment(authHandler *handlers.AuthHandler, walletHandler *handlers.WalletHandler, transferHandler *handlers.TransferHandler, enrollment *handlers.EnrollmentHandler, sessions auth.SessionStore, userLookup ...WalletUserResolver) *http.ServeMux {
	return SetupRoutesWithLiveUpdates(authHandler, walletHandler, transferHandler, enrollment, nil, sessions, userLookup...)
}

// LiveUpdates serves the authenticated WebSocket endpoint that streams live
// wallet state to browser clients.
type LiveUpdates interface {
	ServeHTTP(http.ResponseWriter, *http.Request)
}

// SetupRoutesWithLiveUpdates adds the live-update WebSocket endpoint. Passing
// a nil live handler leaves /ws unavailable rather than exposing an
// unconfigured route.
func SetupRoutesWithLiveUpdates(authHandler *handlers.AuthHandler, walletHandler *handlers.WalletHandler, transferHandler *handlers.TransferHandler, enrollment *handlers.EnrollmentHandler, live LiveUpdates, sessions auth.SessionStore, userLookup ...WalletUserResolver) *http.ServeMux {
	mux := http.NewServeMux()

	register := func(pattern string, handler http.HandlerFunc, method string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != method {
				w.Header().Set("Allow", method)
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if handler == nil {
				http.Error(w, "not configured", http.StatusServiceUnavailable)
				return
			}
			handler(w, r)
		})
	}

	var login, callback, logout, refresh, sessionUser http.HandlerFunc
	var sessionCookieName string
	if authHandler != nil {
		sessionCookieName = authHandler.SessionCookieName
		login = authHandler.Login
		callback = authHandler.Register
		logout = authHandler.Logout
		refresh = authHandler.Refresh
		sessionUser = authHandler.SessionUser
	}
	register("/auth/login", login, http.MethodGet)
	register("/auth/callback", callback, http.MethodGet)
	register("/auth/register", callback, http.MethodGet)
	register("/auth/logout", logout, http.MethodPost)
	register("/auth/refresh", refresh, http.MethodPost)
	register("/auth/me", sessionUser, http.MethodGet)
	mux.HandleFunc("/protected/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not configured", http.StatusServiceUnavailable)
	})

	var overview, history, incoming http.HandlerFunc
	if walletHandler != nil {
		overview, history, incoming = walletHandler.Overview, walletHandler.History, walletHandler.Incoming
	}
	registerWallet := func(path, method string, handler http.HandlerFunc, resolve func(http.Handler) http.Handler) {
		register(path, func(w http.ResponseWriter, r *http.Request) {
			if handler == nil {
				http.Error(w, "not configured", http.StatusServiceUnavailable)
				return
			}
			var protected http.Handler = http.Handler(handler)
			if resolve != nil {
				protected = resolve(protected)
			}
			protected = middleware.RequireAuthWithCookie(sessions, sessionCookieName, protected)
			protected.ServeHTTP(w, r)
		}, method)
	}
	var userStore WalletUserResolver
	if len(userLookup) > 0 {
		userStore = userLookup[0]
	}
	resolveWalletUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if userStore == nil {
				http.Error(w, "not configured", http.StatusServiceUnavailable)
				return
			}
			discordUser, ok := middleware.AuthenticatedUser(r.Context())
			if !ok {
				http.Error(w, "authentication required", http.StatusUnauthorized)
				return
			}
			user, err := userStore.GetUserByDiscordID(r.Context(), discordUser.DiscordID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					apperrors.WriteHTTP(w, apperrors.New("authenticated user is not registered", http.StatusUnauthorized))
					return
				}
				apperrors.WriteHTTP(w, err)
				return
			}
			if user.ID <= 0 {
				apperrors.WriteHTTP(w, apperrors.New("authenticated user is not registered", http.StatusUnauthorized))
				return
			}
			next.ServeHTTP(w, r.WithContext(handlers.WithWalletUserID(r.Context(), user.ID)))
		})
	}
	registerWallet("/wallet", http.MethodGet, overview, resolveWalletUser)
	registerWallet("/wallet/{accountId}/history", http.MethodGet, history, resolveWalletUser)
	registerWallet("/wallet/{accountId}/incoming", http.MethodGet, incoming, resolveWalletUser)
	if enrollment != nil {
		registerWallet("GET /wallet/enrollment", http.MethodGet, enrollment.ServeHTTP, resolveWalletUser)
		registerWallet("POST /wallet/enrollment", http.MethodPost, enrollment.ServeHTTP, resolveWalletUser)
		registerWallet("/wallet/enrollment/challenge", http.MethodPost, enrollment.Challenge, resolveWalletUser)
		registerWallet("GET /wallet/preferences", http.MethodGet, enrollment.Preferences, resolveWalletUser)
		registerWallet("PUT /wallet/preferences", http.MethodPut, enrollment.Preferences, resolveWalletUser)
	}
	var transfer, prepareTransfer, prepareClaim, submitClaim, getRepresentativeStatus, prepareRepresentativeChange, changeRepresentative http.HandlerFunc
	if transferHandler != nil {
		transfer, prepareTransfer = transferHandler.Transfer, transferHandler.Prepare
		prepareClaim, submitClaim = transferHandler.PrepareClaim, transferHandler.SubmitClaim
		getRepresentativeStatus = transferHandler.GetRepresentativeStatus
		prepareRepresentativeChange, changeRepresentative = transferHandler.PrepareRepresentativeChange, transferHandler.ChangeRepresentative
	}
	registerWallet("/wallet/{accountId}/claim/prepare", http.MethodPost, prepareClaim, resolveWalletUser)
	registerWallet("/wallet/{accountId}/claim", http.MethodPost, submitClaim, resolveWalletUser)
	registerWallet("/wallet/{accountId}/representative/status", http.MethodGet, getRepresentativeStatus, resolveWalletUser)
	registerWallet("/wallet/{accountId}/representative/prepare", http.MethodPost, prepareRepresentativeChange, resolveWalletUser)
	registerWallet("/wallet/{accountId}/representative", http.MethodPost, changeRepresentative, resolveWalletUser)
	registerTransfer := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if transfer == nil {
			http.Error(w, "not configured", http.StatusServiceUnavailable)
			return
		}
		var protected http.Handler = transfer
		protected = resolveWalletUser(protected)
		protected = middleware.RequireAuthWithCookie(sessions, sessionCookieName, protected)
		protected.ServeHTTP(w, r)
	}
	var userAccount, userBalance http.HandlerFunc
	if userStore != nil {
		userAccount = handlers.NewUserHandler(userStore).AccountAddress
		if walletHandler != nil && walletHandler.Wallet != nil {
			userBalance = handlers.NewUserHandlerWithBalance(userStore, walletHandler.Wallet).Balance
		}
	}
	register("/users/{discordId}/account", userAccount, http.MethodGet)
	register("/users/{discordId}/balance", userBalance, http.MethodGet)

	mux.HandleFunc("/wallet/{accountId}/transfer/prepare", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if prepareTransfer == nil {
			http.Error(w, "not configured", http.StatusServiceUnavailable)
			return
		}
		var protected http.Handler = prepareTransfer
		protected = resolveWalletUser(protected)
		protected = middleware.RequireAuthWithCookie(sessions, sessionCookieName, protected)
		protected.ServeHTTP(w, r)
	})
	mux.HandleFunc("/wallet/{accountId}/transfer", registerTransfer)
	if transferHandler != nil {
		mux.HandleFunc("/send-requests/{sendRequestID}/events", transferHandler.SendRequestEvents)
	}
	if live != nil {
		var protected http.Handler = live
		protected = resolveWalletUser(protected)
		protected = middleware.RequireAuthWithCookie(sessions, sessionCookieName, protected)
		mux.HandleFunc("/ws", protected.ServeHTTP)
	}
	return mux
}
