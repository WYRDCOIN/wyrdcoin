package bot

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestGatewayIdentifiesAndDoesNotSendInvalidDispatchAck(t *testing.T) {
	upgrader := websocket.Upgrader{}
	serverConnCh := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		serverConnCh <- conn
	}))
	defer server.Close()
	wsURL := "ws" + server.URL[len("http"):]
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientConn.Close()
	serverConn := <-serverConnCh
	defer serverConn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &gateway{conn: clientConn, log: slog.New(slog.NewTextHandler(discard{}, nil))}
	done := make(chan struct{})
	defer close(done)
	hello := event{Op: opHello, D: json.RawMessage(`{"heartbeat_interval":3600000}`)}
	if err := g.handleEvent(ctx, "bot-token", hello, func(event) error { return nil }, done); err != nil {
		t.Fatal(err)
	}
	_, payload, err := serverConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var identify struct {
		Op int `json:"op"`
		D  struct {
			Intents int `json:"intents"`
		} `json:"d"`
	}
	if err := json.Unmarshal(payload, &identify); err != nil {
		t.Fatal(err)
	}
	if identify.Op != opIdentify || identify.D.Intents != 1 {
		t.Fatalf("identify = %+v, want identify with GUILDS intent", identify)
	}

	called := false
	dispatch := event{Op: opDispatch, S: ptr(10), D: json.RawMessage(`{}`)}
	if err := g.handleEvent(ctx, "bot-token", dispatch, func(event) error { called = true; return nil }, done); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("dispatch handler was not called")
	}
	_ = serverConn.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
	if _, _, err := serverConn.ReadMessage(); err == nil {
		t.Fatal("client sent a frame after dispatch; dispatch events are not ACKed with gateway opcode 11")
	}
}

// TestGatewayRunReturnsErrorWhenConnectionDies verifies that a dead gateway
// connection makes run return an error instead of looping forever on the
// broken socket; reconnecting is the caller's job (it must dial fresh).
func TestGatewayRunReturnsErrorWhenConnectionDies(t *testing.T) {
	upgrader := websocket.Upgrader{}
	serverConnCh := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		serverConnCh <- conn
	}))
	defer server.Close()

	wsURL := "ws" + server.URL[len("http"):]
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}

	serverConn := <-serverConnCh
	_ = serverConn.Close() // kill the connection from the server side

	g := &gateway{conn: clientConn, log: slog.New(slog.NewTextHandler(discard{}, nil))}
	runErr := make(chan error, 1)
	go func() {
		runErr <- g.run(context.Background(), "bot-token", func(event) error { return nil })
	}()

	select {
	case err := <-runErr:
		if err == nil {
			t.Fatal("run returned nil after the connection died")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after the connection died; the dead socket is being reused")
	}
}

func ptr[T any](v T) *T { return &v }
