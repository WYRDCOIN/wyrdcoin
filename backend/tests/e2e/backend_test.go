//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/db"
	"github.com/wyrdcoin/backend/internal/models"
)

func runWalletJourney(t *testing.T, endpoint string, sign func(block map[string]string, root, threshold string) (signature, work, hash string)) {
	t.Helper()
	discord := fakeDiscord(t)
	baseURL, database := startBackend(t, discord.URL, endpoint)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		origin := req.URL.Scheme + "://" + req.URL.Host
		if len(via) > 2 || (origin != baseURL && origin != discord.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}}

	request(t, client, baseURL, http.MethodGet, "/wallet", nil, http.StatusUnauthorized, nil)
	request(t, client, baseURL, http.MethodGet, "/auth/callback?code="+oauthCode+"&state=unbound", nil, http.StatusBadRequest, nil)

	// Follow the authorization redirect and callback with a real cookie jar.
	type profile struct {
		User struct {
			DiscordID string `json:"discord_id"`
			Username  string `json:"username"`
			Verified  bool   `json:"verified"`
		} `json:"user"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	var login profile
	request(t, client, baseURL, http.MethodGet, "/auth/login", nil, http.StatusOK, &login)
	if login.User.DiscordID != discordID || login.User.Username != "wallet-tester" || !login.User.Verified || !login.ExpiresAt.After(time.Now()) {
		t.Fatalf("login profile = %+v", login)
	}
	var me profile
	request(t, client, baseURL, http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if me.User != login.User {
		t.Fatalf("session profile = %+v, want %+v", me.User, login.User)
	}

	// Assign the funded dev fixture to the user created by OAuth.
	provisionAccount(t, database)
	type walletResponse struct {
		Accounts []struct {
			ID, Balance, Incoming, Total string
		} `json:"accounts"`
	}
	assertBalance := func(want string) string {
		t.Helper()
		var wallet walletResponse
		request(t, client, baseURL, http.MethodGet, "/wallet", nil, http.StatusOK, &wallet)
		if len(wallet.Accounts) != 1 || wallet.Accounts[0].ID != sender || wallet.Accounts[0].Balance != want || wallet.Accounts[0].Total != want || wallet.Accounts[0].Incoming != "0" {
			t.Fatalf("wallet = %+v, want account %s with balance %s", wallet, sender, want)
		}
		return wallet.Accounts[0].ID
	}
	walletPath := "/wallet/" + assertBalance(devGenesisBalance)
	var intent struct {
		ID            string            `json:"transfer_id"`
		WorkRoot      string            `json:"work_root"`
		WorkThreshold string            `json:"work_threshold"`
		Block         map[string]string `json:"block"`
	}
	request(t, client, baseURL, http.MethodPost, walletPath+"/transfer/prepare", map[string]string{"recipient": recipient, "amount": "40"}, http.StatusOK, &intent)
	if intent.ID == "" || intent.WorkRoot != devGenesisHash || intent.Block["previous"] != devGenesisHash || intent.Block["account"] != sender || intent.Block["balance"] != devBalanceAfterTransfer || intent.Block["link_as_account"] != recipient || intent.Block["signature"] != "" || intent.Block["work"] != "" {
		t.Fatalf("unexpected unsigned transfer: %+v", intent)
	}
	sig, pow, wantHash := sign(intent.Block, intent.WorkRoot, intent.WorkThreshold)
	var submitted struct{ Hash string }
	request(t, client, baseURL, http.MethodPost, walletPath+"/transfer", map[string]string{
		"transfer_id": intent.ID, "signature": sig, "work": pow,
	}, http.StatusOK, &submitted)
	if !strings.EqualFold(submitted.Hash, wantHash) {
		t.Fatalf("submitted hash = %q, want %q", submitted.Hash, wantHash)
	}
	// Node acceptance can precede confirmation. Wait for the dev send to
	// confirm before reading the confirmed funds view.
	waitForConfirmation(t, endpoint, submitted.Hash)
	assertBalance(devBalanceAfterTransfer)
	var history struct {
		History []struct{ Account, Amount string }
	}
	request(t, client, baseURL, http.MethodGet, walletPath+"/history?count=1", nil, http.StatusOK, &history)
	if len(history.History) != 1 || history.History[0].Account != recipient || history.History[0].Amount != "40" {
		t.Fatalf("wallet history = %+v, want the outgoing transfer as the newest entry", history)
	}

	incomingPath := "/wallet/" + recipient + "/incoming"
	request(t, &http.Client{Timeout: 5 * time.Second}, baseURL, http.MethodGet, incomingPath, nil, http.StatusUnauthorized, nil)
	request(t, client, baseURL, http.MethodGet, incomingPath, nil, http.StatusNotFound, nil)
	recipientClient := openRecipientSession(t, baseURL, database)
	var funds walletResponse
	request(t, recipientClient, baseURL, http.MethodGet, "/wallet", nil, http.StatusOK, &funds)
	if len(funds.Accounts) != 1 || funds.Accounts[0].ID != recipient || funds.Accounts[0].Balance != "0" || funds.Accounts[0].Incoming != "40" || funds.Accounts[0].Total != "40" {
		t.Fatalf("unopened recipient funds = %+v", funds)
	}
	var incoming struct {
		Account, Next string
		Incoming      []struct{ Reference, Sender, Amount string }
	}
	request(t, recipientClient, baseURL, http.MethodGet, incomingPath+"?count=1", nil, http.StatusOK, &incoming)
	if incoming.Account != recipient || incoming.Next != "" || len(incoming.Incoming) != 1 || !strings.EqualFold(incoming.Incoming[0].Reference, submitted.Hash) || incoming.Incoming[0].Sender != sender || incoming.Incoming[0].Amount != "40" {
		t.Fatalf("unopened recipient incoming = %+v", incoming)
	}
	request(t, recipientClient, baseURL, http.MethodGet, "/wallet/"+recipient+"/history", nil, http.StatusOK, &history)
	if history.History == nil || len(history.History) != 0 {
		t.Fatalf("unclaimed transfer appeared in history: %+v", history)
	}

	waitForConfirmation(t, endpoint, claimDevTransfer(t, endpoint, submitted.Hash))
	request(t, recipientClient, baseURL, http.MethodGet, "/wallet", nil, http.StatusOK, &funds)
	if len(funds.Accounts) != 1 || funds.Accounts[0].Balance != "40" || funds.Accounts[0].Incoming != "0" || funds.Accounts[0].Total != "40" {
		t.Fatalf("recipient funds after claim = %+v", funds)
	}
	request(t, recipientClient, baseURL, http.MethodGet, incomingPath, nil, http.StatusOK, &incoming)
	if incoming.Incoming == nil || len(incoming.Incoming) != 0 || incoming.Next != "" {
		t.Fatalf("recipient incoming after claim = %+v", incoming)
	}

	request(t, client, baseURL, http.MethodPost, "/auth/logout", nil, http.StatusNoContent, nil)
	request(t, client, baseURL, http.MethodGet, "/auth/me", nil, http.StatusUnauthorized, nil)
	request(t, client, baseURL, http.MethodGet, "/wallet", nil, http.StatusUnauthorized, nil)
}

func waitForConfirmation(t *testing.T, endpoint, hash string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	client := &http.Client{Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	for {
		var block struct{ Confirmed string }
		if err := nodeRPC(ctx, client, endpoint, map[string]string{"action": "block_info", "hash": hash}, &block); err != nil {
			t.Fatal(err)
		}
		if block.Confirmed == "true" {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("dev block %s not confirmed: %v", hash, ctx.Err())
		case <-ticker.C:
		}
	}
}

// Assign a second test identity an unopened account so the same confirmed
// incoming transfer can be checked with both an owner and a non-owner session.
func openRecipientSession(t *testing.T, baseURL, database string) *http.Client {
	t.Helper()
	conn, err := db.Connect(db.DatabaseConfig{DSN: database})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	user := models.DiscordUser{DiscordID: "test-recipient"}
	if _, err := conn.DB().ExecContext(t.Context(), `INSERT INTO users (discord_id, nano_account) VALUES (?, ?)`, user.DiscordID, recipient); err != nil {
		t.Fatal(err)
	}
	store, err := auth.NewSQLiteSessionStore(conn.DB())
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Create(user, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(origin, []*http.Cookie{{Name: auth.DefaultSessionCookieName, Value: session.SessionToken}})
	return &http.Client{Jar: jar, Timeout: 5 * time.Second}
}

func provisionAccount(t *testing.T, database string) {
	t.Helper()
	conn, err := db.Connect(db.DatabaseConfig{DSN: database})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	result, err := conn.DB().ExecContext(t.Context(), `UPDATE users SET nano_account = ? WHERE discord_id = ?`, sender, discordID)
	if err != nil {
		t.Fatal(err)
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		t.Fatalf("assign account to OAuth-created user: %d rows (%v)", count, err)
	}
}

func request(t *testing.T, client *http.Client, baseURL, method, path string, payload map[string]string, wantStatus int, out any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = strings.NewReader(string(data))
	}
	req, err := http.NewRequestWithContext(t.Context(), method, baseURL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPost {
		req.Header.Set("Origin", baseURL)
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, wantStatus, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("decode %s %s: %v", method, path, err)
		}
	}
}

func startBackend(t *testing.T, discordURL, nodeURL string) (baseURL, database string) {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "backend.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-ldflags",
		"-X github.com/wyrdcoin/backend/internal/auth.discordAPIBaseURL="+discordURL, "-o", binary, ".")
	build.Dir = "../.."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build backend: %v\n%s", err, output)
	}

	host, port := freeLoopbackAddress(t)
	baseURL = "http://" + net.JoinHostPort(host, port)
	database = filepath.Join(dir, "e2e.db")
	cmd := exec.CommandContext(t.Context(), binary)
	cmd.Dir = dir // Do not read the developer's .env file.
	cmd.Env = []string{
		"SERVER_HOST=" + host, "SERVER_PORT=" + port, "DATABASE_DSN=" + database,
		"NANO_RPC_URL=" + nodeURL, "APP_ENV=test",
		"DISCORD_CLIENT_ID=" + oauthClientID, "DISCORD_CLIENT_SECRET=" + oauthSecret,
		"DISCORD_REDIRECT_URI=" + baseURL + "/auth/callback",
	}
	exit := startProcess(t, cmd, "backend")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	probe := &http.Client{Timeout: time.Second}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-exit:
			t.Fatalf("backend exited during startup: %v", err)
		case <-ctx.Done():
			t.Fatalf("backend did not become healthy: %v", ctx.Err())
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health", nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := probe.Do(req)
			if err == nil {
				var health map[string]string
				decodeErr := json.NewDecoder(resp.Body).Decode(&health)
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK && decodeErr == nil && health["status"] == "ok" && health["node"] == "ok" && health["database"] == "ok" {
					return baseURL, database
				}
			}
		}
	}
}

func freeLoopbackAddress(t *testing.T) (host, port string) {
	t.Helper()
	// Release the port just before launch. A process that loses the bind
	// race will exit and fail its startup check.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, port, err = net.SplitHostPort(listener.Addr().String())
	if closeErr := listener.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

func startProcess(t *testing.T, cmd *exec.Cmd, name string) <-chan error {
	t.Helper()
	logs, err := os.Create(filepath.Join(cmd.Dir, name+".log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })
	cmd.Stdout, cmd.Stderr = logs, logs
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", name, err)
	}
	exit := make(chan error, 1)
	go func() {
		exit <- cmd.Wait()
		close(exit)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exit
		if t.Failed() {
			if data, err := os.ReadFile(logs.Name()); err == nil {
				t.Logf("%s output:\n%s", name, data)
			}
		}
	})
	return exit
}
