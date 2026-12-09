package liveupdates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/wyrdcoin/backend/handlers"
	"github.com/wyrdcoin/backend/internal/services"
)

type fakeFunds struct {
	mu    sync.Mutex
	funds services.WalletFunds
	err   error
}

func (f *fakeFunds) GetWalletFunds(context.Context, int64) (services.WalletFunds, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return services.WalletFunds{}, f.err
	}
	return f.funds, nil
}

func (f *fakeFunds) set(funds services.WalletFunds) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.funds = funds
}

type fakePending struct {
	mu      sync.Mutex
	pending []services.PendingRequest
	err     error
}

func (p *fakePending) ListPendingRequests(context.Context, int64) ([]services.PendingRequest, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	return p.pending, nil
}

func (p *fakePending) set(pending []services.PendingRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending = pending
}

func newTestService(t *testing.T) (*Service, *fakeFunds, *fakePending) {
	t.Helper()
	funds := &fakeFunds{funds: services.WalletFunds{ID: "wyrd_account", Balance: "100", Incoming: "0", Total: "100"}}
	pending := &fakePending{}
	service := NewService(funds, pending)
	t.Cleanup(func() { _ = service.Close() })
	return service, funds, pending
}

// serve wraps the service so tests can attach a wallet user ID the way the
// production middleware chain does.
func serve(userID int64, service *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.ServeHTTP(w, r.WithContext(handlers.WithWalletUserID(r.Context(), userID)))
	})
}

// testClient pumps inbound frames on a goroutine so negative checks never set
// a read deadline; gorilla corrupts connection state after a read timeout.
type testClient struct {
	conn *websocket.Conn
	msgs chan map[string]any
}

func dialClient(t *testing.T, server *httptest.Server, origin string) *testClient {
	t.Helper()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	conn, _, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		t.Fatalf("dial WebSocket: %v", err)
	}
	client := &testClient{conn: conn, msgs: make(chan map[string]any, 16)}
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

func (c *testClient) next(t *testing.T, timeout time.Duration) map[string]any {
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

func (c *testClient) expectNone(t *testing.T, quiet time.Duration) {
	t.Helper()
	select {
	case message, ok := <-c.msgs:
		if ok {
			t.Fatalf("received an unexpected message: %v", message)
		}
	case <-time.After(quiet):
	}
}

func (c *testClient) expectClosed(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case message, ok := <-c.msgs:
		if ok {
			t.Fatalf("received a message before close: %v", message)
		}
	case <-time.After(timeout):
		t.Fatal("connection stayed open; want closure")
	}
}

func TestServeHTTPRequiresWalletUser(t *testing.T) {
	service, _, _ := newTestService(t)
	server := httptest.NewServer(service)
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err == nil {
		_ = conn.Close()
		t.Fatal("dial without a wallet user succeeded, want failure")
	}
}

func TestCrossOriginHandshakeIsRejected(t *testing.T) {
	service, _, _ := newTestService(t)
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Origin": {"https://evil.example"}})
	if err == nil {
		_ = conn.Close()
		t.Fatal("cross-origin handshake succeeded, want rejection")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("rejection status = %v, want 403", resp)
	}
}

func TestSnapshotThenDeltaUpdates(t *testing.T) {
	service, funds, pending := newTestService(t)
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	client := dialClient(t, server, "http://"+server.Listener.Addr().String())

	snapshot := client.next(t, 2*time.Second)
	if snapshot["type"] != "snapshot" {
		t.Fatalf("first message = %v, want snapshot", snapshot)
	}
	balance, ok := snapshot["balance"].(map[string]any)
	if !ok || balance["id"] != "wyrd_account" || balance["balance"] != "100" || balance["total"] != "100" {
		t.Fatalf("snapshot balance = %v", snapshot["balance"])
	}
	if pendingList, ok := snapshot["pending"].([]any); !ok || len(pendingList) != 0 {
		t.Fatalf("snapshot pending = %v, want []", snapshot["pending"])
	}

	// Unchanged state produces no messages.
	if err := service.Refresh(context.Background(), 7); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	client.expectNone(t, 150*time.Millisecond)

	// Balance changes publish only a balance message.
	funds.set(services.WalletFunds{ID: "wyrd_account", Balance: "60", Incoming: "40", Total: "100"})
	if err := service.Refresh(context.Background(), 7); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	balanceMsg := client.next(t, 2*time.Second)
	if balanceMsg["type"] != "balance" {
		t.Fatalf("message = %v, want balance", balanceMsg)
	}
	if updated, ok := balanceMsg["balance"].(map[string]any); !ok || updated["balance"] != "60" || updated["incoming"] != "40" {
		t.Fatalf("balance message = %v", balanceMsg["balance"])
	}

	// Pending changes publish only a pending message.
	pending.set([]services.PendingRequest{{Type: "transfer", Account: "wyrd_account", Recipient: "wyrd_other", Amount: "40", ExpiresAt: time.Now().UTC().Add(5 * time.Minute)}})
	if err := service.Refresh(context.Background(), 7); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	pendingMsg := client.next(t, 2*time.Second)
	if pendingMsg["type"] != "pending" {
		t.Fatalf("message = %v, want pending", pendingMsg)
	}
	items, ok := pendingMsg["pending"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("pending message = %v", pendingMsg["pending"])
	}
	item, ok := items[0].(map[string]any)
	if !ok || item["type"] != "transfer" || item["amount"] != "40" || item["recipient"] != "wyrd_other" {
		t.Fatalf("pending item = %v", items[0])
	}

	// Repeated identical refreshes stay quiet.
	if err := service.Refresh(context.Background(), 7); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	client.expectNone(t, 150*time.Millisecond)
}

func TestNotifyRefreshesConnectedUser(t *testing.T) {
	service, funds, _ := newTestService(t)
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	client := dialClient(t, server, "")
	client.next(t, 2*time.Second) // snapshot

	funds.set(services.WalletFunds{ID: "wyrd_account", Balance: "50", Incoming: "0", Total: "50"})
	service.Notify(7)
	msg := client.next(t, 2*time.Second)
	if msg["type"] != "balance" {
		t.Fatalf("message after Notify = %v, want balance", msg)
	}
}

func TestRunPollsConnectedUsers(t *testing.T) {
	service, funds, _ := newTestService(t)
	service.interval = 50 * time.Millisecond
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	client := dialClient(t, server, "")
	client.next(t, 2*time.Second) // snapshot

	runCtx, stopRun := context.WithCancel(context.Background())
	t.Cleanup(stopRun)
	go service.Run(runCtx)

	funds.set(services.WalletFunds{ID: "wyrd_account", Balance: "42", Incoming: "0", Total: "42"})
	msg := client.next(t, 3*time.Second)
	if msg["type"] != "balance" {
		t.Fatalf("polled message = %v, want balance", msg)
	}
	if updated, ok := msg["balance"].(map[string]any); !ok || updated["balance"] != "42" {
		t.Fatalf("polled balance = %v", msg["balance"])
	}
}

func TestMultipleConnectionsForUserReceiveUpdates(t *testing.T) {
	service, funds, _ := newTestService(t)
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	first := dialClient(t, server, "")
	second := dialClient(t, server, "")
	first.next(t, 2*time.Second)
	second.next(t, 2*time.Second)

	funds.set(services.WalletFunds{ID: "wyrd_account", Balance: "1", Incoming: "0", Total: "1"})
	if err := service.Refresh(context.Background(), 7); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	for _, client := range []*testClient{first, second} {
		msg := client.next(t, 2*time.Second)
		if msg["type"] != "balance" {
			t.Fatalf("message = %v, want balance", msg)
		}
	}
}

func TestClientMessageClosesConnection(t *testing.T) {
	service, _, _ := newTestService(t)
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	client := dialClient(t, server, "")
	client.next(t, 2*time.Second) // snapshot
	if err := client.conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"refresh"}`)); err != nil {
		t.Fatalf("write: %v", err)
	}
	client.expectClosed(t, 2*time.Second)
}

func TestSnapshotFailureSendsErrorAndCloses(t *testing.T) {
	service, funds, _ := newTestService(t)
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	funds.err = errors.New("node down")
	client := dialClient(t, server, "")
	msg := client.next(t, 2*time.Second)
	if msg["type"] != "error" {
		t.Fatalf("message = %v, want error", msg)
	}
	if message, ok := msg["message"].(string); !ok || message == "" {
		t.Fatalf("error message = %v", msg["message"])
	}
	client.expectClosed(t, 2*time.Second)
}

func TestCloseDisconnectsClients(t *testing.T) {
	service, _, _ := newTestService(t)
	server := httptest.NewServer(serve(7, service))
	t.Cleanup(server.Close)
	client := dialClient(t, server, "")
	client.next(t, 2*time.Second)
	if err := service.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	client.expectClosed(t, 2*time.Second)
}
