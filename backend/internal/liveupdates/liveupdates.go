// Package liveupdates streams authenticated users' wallet state to browser
// clients over WebSocket. It publishes a snapshot on connect, then balance
// and pending-request messages whenever the user's funds or prepared transfer
// and claim intents change. The backend never accepts application messages
// from clients; updates are detected locally (intent changes) and by
// periodically re-reading the ledger for connected users.
package liveupdates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/wyrdcoin/backend/handlers"
	"github.com/wyrdcoin/backend/internal/services"
)

const (
	// DefaultPollInterval is how often connected users' ledger state is
	// re-read so incoming transfers appear without client polling.
	DefaultPollInterval = 5 * time.Second

	// sendQueueSize buffers outbound messages per connection. A client that
	// cannot keep up is disconnected and can resync with a fresh snapshot.
	sendQueueSize = 32

	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10

	// maxMessageSize bounds any inbound frame; the server accepts none.
	maxMessageSize = 512
)

// BalanceReader provides the authenticated user's wallet funds.
type BalanceReader interface {
	GetWalletFunds(ctx context.Context, userID int64) (services.WalletFunds, error)
}

// PendingLister provides the authenticated user's pending transfer and claim
// intents.
type PendingLister interface {
	ListPendingRequests(ctx context.Context, userID int64) ([]services.PendingRequest, error)
}

// Service owns the WebSocket connections and publishes live wallet updates.
type Service struct {
	funds    BalanceReader
	pending  PendingLister
	interval time.Duration

	upgrader websocket.Upgrader

	mu      sync.Mutex
	clients map[*Client]struct{}

	statesMu sync.Mutex
	states   map[int64]*userState
}

// userState caches the last published state per user so only actual changes
// are broadcast.
type userState struct {
	mu          sync.Mutex
	lastBalance services.WalletFunds
	lastPending []services.PendingRequest
	initialized bool
}

// Client is one authenticated WebSocket connection.
type Client struct {
	service   *Service
	userID    int64
	conn      *websocket.Conn
	out       chan []byte
	stop      chan struct{}
	writeMu   sync.Mutex
	closeOnce sync.Once
}

// NewService constructs a live-update service with the default poll interval.
func NewService(funds BalanceReader, pending PendingLister) *Service {
	return &Service{
		funds:    funds,
		pending:  pending,
		interval: DefaultPollInterval,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  512,
			WriteBufferSize: 512,
			CheckOrigin:     sameOrigin,
		},
		clients: map[*Client]struct{}{},
		states:  map[int64]*userState{},
	}
}

// sameOrigin accepts handshakes without an Origin header (non-browser
// clients) and rejects browsers connecting from another site. Session
// cookies are SameSite=Lax, so cross-site handshakes also lack credentials;
// this check is defense in depth.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

// ServeHTTP upgrades an authenticated request to a WebSocket and streams the
// user's live state. It must run behind the session and wallet-user middleware
// so the request context carries a persistent user ID.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	userID, ok := handlers.WalletUserID(r.Context())
	if !ok {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade has already written the failure response.
	}
	client := s.register(userID, conn)
	go client.writePump()

	snapshot, err := s.snapshot(r.Context(), userID)
	if err != nil {
		client.fail(errorMessage{Type: "error", Message: "wallet state is unavailable"})
		return
	}
	if err := client.enqueue(mustJSON(snapshot)); err != nil {
		s.remove(client)
		return
	}
	client.readPump()
}

// Notify implements services.LiveNotifier. It never blocks the caller; the
// refresh runs on its own goroutine and per-user locking coalesces bursts.
func (s *Service) Notify(userID int64) {
	go s.refreshQuietly(context.Background(), userID)
}

// Run periodically re-reads ledger state for every connected user and
// publishes changes. It returns when ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, userID := range s.connectedUserIDs() {
				s.refreshQuietly(ctx, userID)
			}
			s.pruneStates()
		}
	}
}

// Close disconnects all live clients.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	clients := make([]*Client, 0, len(s.clients))
	for client := range s.clients {
		clients = append(clients, client)
	}
	s.mu.Unlock()
	for _, client := range clients {
		client.drop()
	}
	return nil
}

func (s *Service) register(userID int64, conn *websocket.Conn) *Client {
	client := &Client{
		service: s,
		userID:  userID,
		conn:    conn,
		out:     make(chan []byte, sendQueueSize),
		stop:    make(chan struct{}),
	}
	s.mu.Lock()
	s.clients[client] = struct{}{}
	s.mu.Unlock()
	return client
}

func (s *Service) remove(client *Client) {
	s.mu.Lock()
	delete(s.clients, client)
	s.mu.Unlock()
	client.drop()
}

// connectedUserIDs returns the distinct users with at least one connection.
func (s *Service) connectedUserIDs() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[int64]struct{}{}
	ids := make([]int64, 0, len(s.clients))
	for client := range s.clients {
		if _, ok := seen[client.userID]; ok {
			continue
		}
		seen[client.userID] = struct{}{}
		ids = append(ids, client.userID)
	}
	return ids
}

func (s *Service) stateFor(userID int64) *userState {
	s.statesMu.Lock()
	defer s.statesMu.Unlock()
	state, ok := s.states[userID]
	if !ok {
		state = &userState{}
		s.states[userID] = state
	}
	return state
}

// pruneStates forgets cached state for users without connections.
func (s *Service) pruneStates() {
	connected := map[int64]struct{}{}
	for _, userID := range s.connectedUserIDs() {
		connected[userID] = struct{}{}
	}
	s.statesMu.Lock()
	defer s.statesMu.Unlock()
	for userID := range s.states {
		if _, ok := connected[userID]; !ok {
			delete(s.states, userID)
		}
	}
}

// Refresh re-reads the user's funds and pending intents and publishes only
// the parts that changed since the last publish.
func (s *Service) Refresh(ctx context.Context, userID int64) error {
	funds, err := s.funds.GetWalletFunds(ctx, userID)
	if err != nil {
		return err
	}
	pending, err := s.pending.ListPendingRequests(ctx, userID)
	if err != nil {
		return err
	}
	if pending == nil {
		pending = []services.PendingRequest{}
	}
	state := s.stateFor(userID)
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.initialized || funds != state.lastBalance {
		if err := s.broadcast(userID, balanceMessage{Type: "balance", Balance: funds}); err != nil {
			return err
		}
		state.lastBalance = funds
	}
	if !state.initialized || !equalPending(state.lastPending, pending) {
		if err := s.broadcast(userID, pendingMessage{Type: "pending", Pending: pending}); err != nil {
			return err
		}
		state.lastPending = pending
	}
	state.initialized = true
	return nil
}

func (s *Service) refreshQuietly(ctx context.Context, userID int64) {
	_ = s.Refresh(ctx, userID)
}

// snapshot reads the current state and seeds the change cache so the first
// delta messages only report later changes.
func (s *Service) snapshot(ctx context.Context, userID int64) (snapshotMessage, error) {
	funds, err := s.funds.GetWalletFunds(ctx, userID)
	if err != nil {
		return snapshotMessage{}, err
	}
	pending, err := s.pending.ListPendingRequests(ctx, userID)
	if err != nil {
		return snapshotMessage{}, err
	}
	if pending == nil {
		pending = []services.PendingRequest{}
	}
	state := s.stateFor(userID)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.lastBalance = funds
	state.lastPending = pending
	state.initialized = true
	return snapshotMessage{Type: "snapshot", Balance: funds, Pending: pending}, nil
}

// broadcast enqueues payload for every connection of the user.
func (s *Service) broadcast(userID int64, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	s.mu.Lock()
	targets := make([]*Client, 0, len(s.clients))
	for client := range s.clients {
		if client.userID == userID {
			targets = append(targets, client)
		}
	}
	s.mu.Unlock()
	for _, client := range targets {
		_ = client.enqueue(data)
	}
	return nil
}

// enqueue queues a message, dropping the connection if its queue is full so
// the client can reconnect and resync instead of silently missing updates.
func (c *Client) enqueue(data []byte) error {
	select {
	case c.out <- data:
		return nil
	case <-c.stop:
		return errors.New("live update connection is closing")
	default:
		c.drop()
		return errors.New("live update queue overflow")
	}
}

// drop closes the connection and stops its pumps exactly once.
func (c *Client) drop() {
	c.closeOnce.Do(func() {
		close(c.stop)
		_ = c.conn.Close()
	})
}

// fail writes a final error message directly to the connection, then
// disconnects. It bypasses the queue so the message is not lost when the
// pumps stop.
func (c *Client) fail(message errorMessage) {
	c.writeMu.Lock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
	_ = c.conn.WriteMessage(websocket.TextMessage, mustJSON(message))
	c.writeMu.Unlock()
	c.service.remove(c)
}

func (c *Client) writePump() {
	ping := time.NewTicker(pingPeriod)
	defer func() {
		ping.Stop()
		c.service.remove(c)
	}()
	for {
		select {
		case <-c.stop:
			return
		case data := <-c.out:
			c.writeMu.Lock()
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			err := c.conn.WriteMessage(websocket.TextMessage, data)
			c.writeMu.Unlock()
			if err != nil {
				return
			}
		case <-ping.C:
			c.writeMu.Lock()
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			err := c.conn.WriteMessage(websocket.PingMessage, nil)
			c.writeMu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// readPump consumes the connection until it closes. The server does not
// accept application messages; any inbound message ends the session with a
// policy violation.
func (c *Client) readPump() {
	defer c.service.remove(c)
	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
		c.writeMu.Lock()
		_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
		_ = c.conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "messages are not accepted"),
			time.Now().Add(writeWait))
		c.writeMu.Unlock()
		return
	}
}

type snapshotMessage struct {
	Type    string                    `json:"type"`
	Balance services.WalletFunds      `json:"balance"`
	Pending []services.PendingRequest `json:"pending"`
}

type balanceMessage struct {
	Type    string               `json:"type"`
	Balance services.WalletFunds `json:"balance"`
}

type pendingMessage struct {
	Type    string                    `json:"type"`
	Pending []services.PendingRequest `json:"pending"`
}

type errorMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func mustJSON(payload any) []byte {
	data, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{"type":"error","message":"wallet state is unavailable"}`)
	}
	return data
}

func equalPending(a, b []services.PendingRequest) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
