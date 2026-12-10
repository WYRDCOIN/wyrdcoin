package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/logging"
	"github.com/wyrdcoin/backend/internal/models"
)

// setTestEnv pins every environment variable NewApplication reads, so neither
// the developer's shell nor a real .env file in the working directory can
// influence a test. godotenv only applies file values to variables that are
// absent from the environment, so defining each key - even as an empty string,
// which internal/config treats as unset - keeps .env out of the picture.
func setTestEnv(t *testing.T) {
	t.Helper()

	t.Setenv("LOG_LEVEL", "info")
	t.Setenv("LOG_CONSOLE", "true")
	t.Setenv("LOG_FILE", "") // empty selects console-only logging

	t.Setenv("SERVER_HOST", "localhost")
	t.Setenv("SERVER_PORT", "8080")
	t.Setenv("DATABASE_DSN", filepath.Join(t.TempDir(), "test.db"))
	t.Setenv("NANO_RPC_URL", "http://localhost:7076")
	t.Setenv("DISCORD_CLIENT_ID", "test-id")
	t.Setenv("DISCORD_CLIENT_SECRET", "test-secret")
	t.Setenv("DISCORD_REDIRECT_URI", "http://localhost:8080/auth/callback")
}

// TestNewApplication checks wiring against a fresh SQLite file.
func TestNewApplication(t *testing.T) {
	setTestEnv(t)

	app, err := NewApplication()
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	if app == nil {
		t.Fatal("Application should not be nil")
	}
	if app.config == nil {
		t.Fatal("Application config should not be nil")
	}
	if app.logger == nil {
		t.Fatal("Application logger should not be nil")
	}
	if app.db == nil {
		t.Fatal("Application db should not be nil")
	}
	if app.router == nil {
		t.Fatal("Application router should not be nil")
	}
	t.Cleanup(func() { closeApplication(app) })
	callback := httptest.NewRecorder()
	app.router.ServeHTTP(callback, httptest.NewRequest(http.MethodGet, "/auth/callback", nil))
	if callback.Code != http.StatusBadRequest {
		t.Errorf("/auth/callback status = %d, want %d for missing OAuth state", callback.Code, http.StatusBadRequest)
	}

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/wallet"},
		{http.MethodPost, "/wallet/example/transfer/prepare"},
		{http.MethodPost, "/wallet/example/transfer"},
	} {
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(route.method, route.path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want auth rejection", route.method, route.path, w.Code)
		}
	}
	for _, table := range []string{"users", "transactions", "auth_sessions", "transfer_intents"} {
		var name string
		if err := app.db.Connection().DB().QueryRow("SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&name); err != nil {
			t.Errorf("missing migration table %s: %v", table, err)
		}
	}
}

func TestApplicationDoesNotServeWalletPages(t *testing.T) {
	setTestEnv(t)
	app, err := NewApplication()
	if err != nil {
		t.Fatal(err)
	}
	defer closeApplication(app)

	for _, path := range []string{"/", "/history.html", "/styles.css", "/modern-normalize.css", "/api/wallet"} {
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, w.Code)
		}
	}
}

func TestBrowserSessionReachesWalletRoutes(t *testing.T) {
	setTestEnv(t)
	const account = "nano_example"
	nano := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["action"] != "account_balance" || req["account"] != account || req["include_only_confirmed"] != "true" {
			t.Errorf("unexpected Nano request: %v (%v)", req, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"balance":"42","receivable":"0"}`)
	}))
	defer nano.Close()
	t.Setenv("NANO_RPC_URL", nano.URL)
	app, err := NewApplication()
	if err != nil {
		t.Fatal(err)
	}
	defer closeApplication(app)
	user := models.User{DiscordID: "browser-user", NanoAccount: account}
	if err := app.db.Users().CreateUser(t.Context(), &user); err != nil {
		t.Fatal(err)
	}
	store, err := auth.NewSQLiteSessionStore(app.db.Connection().DB())
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Create(models.DiscordUser{DiscordID: user.DiscordID}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	refresh := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	refresh.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: session.SessionToken})
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, refresh)
	cookies := w.Result().Cookies()
	if w.Code != http.StatusOK || len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatalf("refresh = %d, want success with one HttpOnly cookie", w.Code)
	}

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/wallet"},
		{http.MethodGet, "/auth/me"},
		{http.MethodPost, "/auth/refresh"},
		{http.MethodPost, "/auth/logout"},
		{http.MethodPost, "/wallet/" + account + "/transfer"},
	} {
		r := httptest.NewRequest(route.method, route.path, nil)
		r.Header.Set("Authorization", "Bearer "+cookies[0].Value)
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s accepted a session token without a cookie: status %d", route.method, route.path, w.Code)
		}
	}

	for _, tc := range []struct {
		method, path, origin, fetchSite string
		wantStatus                      int
	}{
		{http.MethodGet, "/wallet", "", "same-origin", http.StatusOK},
		{http.MethodPost, "/wallet/" + account + "/transfer/prepare", "http://wallet.example", "same-origin", http.StatusBadRequest},
		{http.MethodPost, "/wallet/" + account + "/transfer/prepare", "http://other.wallet.example", "same-site", http.StatusForbidden},
		{http.MethodPost, "/wallet/" + account + "/transfer", "http://other.example", "", http.StatusForbidden},
		{http.MethodPost, "/auth/logout", "http://other.example", "cross-site", http.StatusForbidden},
		{http.MethodPost, "/auth/refresh", "http://other.example", "cross-site", http.StatusForbidden},
		{http.MethodGet, "/wallet", "", "same-origin", http.StatusOK},
	} {
		r := httptest.NewRequest(tc.method, "http://wallet.example"+tc.path, strings.NewReader(`{}`))
		r.AddCookie(cookies[0])
		r.Header.Set("Content-Type", "application/json")
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", tc.fetchSite)
		}
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, r)
		if w.Code != tc.wantStatus {
			t.Errorf("%s %s (%s) = %d, want %d; body %s", tc.method, tc.path, tc.origin, w.Code, tc.wantStatus, w.Body.String())
		}
		if tc.wantStatus == http.StatusOK && !strings.Contains(w.Body.String(), `"balance":"42"`) {
			t.Errorf("wallet response = %s, want balance from Nano", w.Body.String())
		}
	}
}

func TestApplicationHealth(t *testing.T) {
	setTestEnv(t)
	nano := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || r.Method != http.MethodPost || req["action"] != "version" {
			t.Errorf("unexpected Nano health request: %v (%v)", req, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"rpc_version":"1"}`)
	}))
	defer nano.Close()
	t.Setenv("NANO_RPC_URL", nano.URL)
	app, err := NewApplication()
	if err != nil {
		t.Fatal(err)
	}
	defer closeApplication(app)

	assertHealth := func(code int, status, database, node string) {
		t.Helper()
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
		if w.Code != code || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("health response: %d, headers %v, body %s", w.Code, w.Header(), w.Body.String())
		}
		var got map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 3 || got["status"] != status || got["database"] != database || got["node"] != node {
			t.Errorf("health = %s (%v), want status=%s database=%s node=%s", w.Body.String(), err, status, database, node)
		}
	}
	assertHealth(http.StatusOK, "ok", "ok", "ok")

	for _, method := range []string{http.MethodPost, http.MethodHead} {
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(method, "/health", nil))
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodGet {
			t.Errorf("%s /health = %d (Allow: %s), want 405 (Allow: GET)", method, w.Code, w.Header().Get("Allow"))
		}
	}

	if err := app.db.Close(); err != nil {
		t.Fatal(err)
	}
	assertHealth(http.StatusServiceUnavailable, "unavailable", "unavailable", "ok")
	nano.Close()
	assertHealth(http.StatusServiceUnavailable, "unavailable", "unavailable", "unavailable")
}

// TestNewApplicationUsesEnvConfig verifies the loaded config reflects the environment.
func TestNewApplicationUsesEnvConfig(t *testing.T) {
	setTestEnv(t)
	t.Setenv("SERVER_PORT", "9100")
	t.Setenv("APP_ENV", "test")

	app, err := NewApplication()
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	t.Cleanup(func() { closeApplication(app) })
	if app.config.Server.Port != 9100 {
		t.Errorf("Server.Port = %d, want %d", app.config.Server.Port, 9100)
	}
	if app.config.App.Environment != "test" {
		t.Errorf("App.Environment = %q, want %q", app.config.App.Environment, "test")
	}
}

// TestNewApplicationFileLogging verifies that the logger is wired to the
// configured level and destinations, and that Close releases the log file.
func TestNewApplicationFileLogging(t *testing.T) {
	setTestEnv(t)

	path := filepath.Join(t.TempDir(), "logs", "wyrdcoin.log")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FILE", path)
	t.Setenv("LOG_CONSOLE", "false")

	app, err := NewApplication()
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	if got := app.logger.Level(); got != logging.LevelDebug {
		t.Errorf("logger.Level() = %v, want %v", got, logging.LevelDebug)
	}

	app.logger.Info("hello from main")
	app.router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/auth/callback", nil))

	if err := app.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := app.db.Connection().DB().Ping(); err == nil {
		t.Error("SQLite pool still open after application Close")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	for _, entry := range []string{"[INFO] hello from main", `event=http_request method="GET" route="/auth/callback" status=400`} {
		if !strings.Contains(string(data), entry) {
			t.Errorf("log file = %q, want it to contain %q", string(data), entry)
		}
	}
}

// TestNewApplicationRejectsDisabledLogOutput verifies configuration refuses a
// setup where every log destination is turned off.
func TestNewApplicationRejectsDisabledLogOutput(t *testing.T) {
	setTestEnv(t)
	t.Setenv("LOG_CONSOLE", "false")

	app, err := NewApplication()
	if err == nil {
		defer app.Close()
		t.Fatal("NewApplication() = nil error, want configuration error")
	}
	if app != nil {
		t.Errorf("NewApplication() = %v on error, want nil", app)
	}
}

// TestNewApplicationRejectsInvalidLogLevel verifies bad log levels surface as
// startup errors instead of silently falling back.
func TestNewApplicationRejectsInvalidLogLevel(t *testing.T) {
	setTestEnv(t)
	t.Setenv("LOG_LEVEL", "verbose")

	app, err := NewApplication()
	if err == nil {
		defer app.Close()
		t.Fatal("NewApplication() = nil error, want configuration error")
	}
}

// TestPublicUserAccountLookup verifies the unauthenticated endpoint that maps
// a Discord user ID to the user's public account address.
func TestPublicUserAccountLookup(t *testing.T) {
	setTestEnv(t)
	app, err := NewApplication()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeApplication(app) })

	const account = "wyrd_3is3ai76y7oiurtmsmrhkdj1994dumsqa4my4w6j3gkhy1mbhdri6s8haiaa"
	user := models.User{DiscordID: "public-lookup-user", NanoAccount: account}
	if err := app.db.Users().CreateUser(t.Context(), &user); err != nil {
		t.Fatal(err)
	}

	get := func(discordID string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/users/"+discordID+"/account", nil))
		return w
	}

	w := get("public-lookup-user")
	if w.Code != http.StatusOK {
		t.Fatalf("known user status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["account"] != account {
		t.Errorf("response = %v, want only account %s", got, account)
	}

	if w := get("unknown-user"); w.Code != http.StatusNotFound {
		t.Errorf("unknown user status = %d, want 404; body = %s", w.Code, w.Body.String())
	}

	noAccount := models.User{DiscordID: "no-account-user"}
	if err := app.db.Users().CreateUser(t.Context(), &noAccount); err != nil {
		t.Fatal(err)
	}
	if w := get("no-account-user"); w.Code != http.StatusNotFound {
		t.Errorf("user without account status = %d, want 404; body = %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/users/public-lookup-user/account", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", w.Code)
	}
}
