package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/models"
	"github.com/wyrdcoin/backend/internal/services"
)

// liveClient pumps WebSocket frames on a goroutine so tests never set a read
// deadline; gorilla corrupts connection state after a read timeout.
type liveClient struct {
	conn *websocket.Conn
	msgs chan map[string]any
}

func dialLive(t *testing.T, server *httptest.Server, cookie *http.Cookie) *liveClient {
	t.Helper()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	header := http.Header{}
	if cookie != nil {
		header.Add("Cookie", cookie.Name+"="+cookie.Value)
	}
	conn, resp, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		body := ""
		if resp != nil {
			if data, readErr := io.ReadAll(resp.Body); readErr == nil {
				body = string(data)
			}
		}
		t.Fatalf("dial WebSocket: %v (status %v body %q)", err, resp, body)
	}
	client := &liveClient{conn: conn, msgs: make(chan map[string]any, 16)}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				close(client.msgs)
				return
			}
			var message map[string]any
			if err := json.Unmarshal(data, &message); err != nil {
				t.Errorf("decode message %s: %v", data, err)
				continue
			}
			client.msgs <- message
		}
	}()
	return client
}

func (c *liveClient) next(t *testing.T, timeout time.Duration) map[string]any {
	t.Helper()
	select {
	case message, ok := <-c.msgs:
		if !ok {
			t.Fatal("connection closed; want a message")
		}
		return message
	case <-time.After(timeout):
		t.Fatal("timed out waiting for a message")
		return nil
	}
}

// TestIntegrationLiveUpdates drives the WebSocket endpoint through the real
// application stack: a seeded session, a simulated node, and the wallet
// transfer workflow. Balance and pending-request messages must arrive as the
// workflow changes user state.
func TestIntegrationLiveUpdates(t *testing.T) {
	setTestEnv(t)
	const (
		account   = "wyrd_3is3ai76y7oiurtmsmrhkdj1994dumsqa4my4w6j3gkhy1mbhdri6s8haiaa"
		recipient = "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"
	)
	frontier := strings.Repeat("A", 64)
	signature, work := strings.Repeat("DE", 64), strings.Repeat("01", 8)

	var balance atomic.Value
	balance.Store("100")
	var incoming atomic.Value
	incoming.Store("40")
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || r.Method != http.MethodPost {
			t.Errorf("invalid node request: %s (%v)", r.Method, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var reply any
		switch req.Action {
		case "account_balance":
			reply = map[string]string{"balance": balance.Load().(string), "receivable": incoming.Load().(string)}
		case "account_info":
			reply = map[string]string{"frontier": frontier, "balance": balance.Load().(string), "representative": account}
		case "active_difficulty":
			reply = map[string]string{"network_minimum": "ffc0000000000000"}
		case "process":
			// Applying the send moves the confirmed balance and consumes
			// the incoming funds, like a ledger update.
			balance.Store("60")
			incoming.Store("0")
			reply = map[string]string{"hash": "live-hash"}
		default:
			t.Errorf("unexpected node request: %+v", req)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(node.Close)
	t.Setenv("NANO_RPC_URL", node.URL)
	app, err := NewApplication()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeApplication(app) })
	server := httptest.NewServer(app.router)
	t.Cleanup(server.Close)

	user := models.User{DiscordID: "live-user", NanoAccount: account}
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
	cookie := &http.Cookie{Name: auth.DefaultSessionCookieName, Value: session.SessionToken, Path: "/"}

	// Unauthenticated handshakes are rejected before any upgrade.
	unauthorized, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err == nil {
		_ = unauthorized.Close()
		t.Fatal("unauthenticated WebSocket handshake succeeded, want rejection")
	}

	client := dialLive(t, server, cookie)
	snapshot := client.next(t, 5*time.Second)
	if snapshot["type"] != "snapshot" {
		t.Fatalf("first message = %v, want snapshot", snapshot)
	}
	snapBalance, ok := snapshot["balance"].(map[string]any)
	if !ok || snapBalance["id"] != account || snapBalance["balance"] != "100" || snapBalance["incoming"] != "40" || snapBalance["total"] != "140" {
		t.Fatalf("snapshot balance = %v", snapshot["balance"])
	}
	if pendingList, ok := snapshot["pending"].([]any); !ok || len(pendingList) != 0 {
		t.Fatalf("snapshot pending = %v, want []", snapshot["pending"])
	}

	// Preparing a transfer adds a pending request.
	httpClient := server.Client()
	httpClient.Timeout = 5 * time.Second
	post := func(path, payload string, status int, out any) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", server.URL)
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(cookie)
		resp, err := httpClient.Do(r)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status {
			t.Fatalf("POST %s = %d, want %d: %s", path, resp.StatusCode, status, data)
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				t.Fatalf("decode POST %s: %v", path, err)
			}
		}
	}
	var template services.TransferTemplate
	post("/wallet/"+account+"/transfer/prepare", `{"recipient":"`+recipient+`","amount":"40"}`, http.StatusOK, &template)

	pendingMsg := client.next(t, 5*time.Second)
	if pendingMsg["type"] != "pending" {
		t.Fatalf("message after prepare = %v, want pending", pendingMsg)
	}
	items, ok := pendingMsg["pending"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("pending after prepare = %v", pendingMsg["pending"])
	}
	item, ok := items[0].(map[string]any)
	if !ok || item["type"] != "transfer" || item["recipient"] != recipient || item["amount"] != "40" {
		t.Fatalf("pending item = %v", items[0])
	}

	// Submitting the transfer consumes the intent and changes the balance.
	var result struct{ Hash string }
	post("/wallet/"+account+"/transfer", `{"transfer_id":"`+template.TransferID+`","signature":"`+signature+`","work":"`+work+`"}`, http.StatusOK, &result)
	if result.Hash != "live-hash" {
		t.Fatalf("transfer hash = %q", result.Hash)
	}

	var pendingAfter, balanceAfter map[string]any
	deadline := time.After(5 * time.Second)
	for balanceAfter == nil || pendingAfter == nil {
		select {
		case message, ok := <-client.msgs:
			if !ok {
				t.Fatalf("connection closed; balance=%v pending=%v", balanceAfter, pendingAfter)
			}
			switch message["type"] {
			case "balance":
				balanceAfter, _ = message["balance"].(map[string]any)
			case "pending":
				pendingAfter = message
			}
		case <-deadline:
			t.Fatalf("timed out waiting for updates; balance=%v pending=%v", balanceAfter, pendingAfter)
		}
	}
	if balanceAfter["balance"] != "60" || balanceAfter["incoming"] != "0" || balanceAfter["total"] != "60" {
		t.Fatalf("balance update = %v", balanceAfter)
	}
	if remaining, ok := pendingAfter["pending"].([]any); !ok || len(remaining) != 0 {
		t.Fatalf("pending after submit = %v, want []", pendingAfter["pending"])
	}
}
