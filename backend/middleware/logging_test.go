package middleware

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/logging"
)

func requestTestLogger(t *testing.T) (*logging.Logger, *bytes.Buffer) {
	t.Helper()
	out := new(bytes.Buffer)
	cfg := logging.DefaultConfig()
	cfg.Stdout = out
	logger, err := logging.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := logger.Close(); err != nil {
			t.Error(err)
		}
	})
	return logger, out
}

func TestLogRequestsUsesRoutePatternAndMeasuresElapsedTime(t *testing.T) {
	logger, out := requestTestLogger(t)
	now := time.Unix(0, 0)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /wallet/{accountId}/transfer", func(w http.ResponseWriter, r *http.Request) {
		if out.Len() != 0 {
			t.Error("request was logged before the handler finished")
		}
		now = now.Add(1250 * time.Microsecond)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte("response-secret"))
	})
	handler := logRequests(logger, mux, func() time.Time { return now })
	r := httptest.NewRequest(http.MethodPost, "/wallet/private-account/transfer?code=oauth-secret", strings.NewReader("body-secret"))
	r.Header.Set("Authorization", "Bearer session-secret")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)

	if w.Code != http.StatusConflict || w.Body.String() != "response-secret" || w.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("middleware changed the response: status %d, body %q, headers %v", w.Code, w.Body.String(), w.Header())
	}
	want := `event=http_request method="POST" route="POST /wallet/{accountId}/transfer" status=409 duration_us=1250` + "\n"
	if got := out.String(); !strings.HasSuffix(got, want) || strings.Count(got, "\n") != 1 {
		t.Errorf("log = %q, want one entry with fields %q", got, want)
	}
	for _, secret := range []string{"private-account", "oauth-secret", "session-secret", "body-secret", "response-secret"} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("log exposed %q", secret)
		}
	}
}

func TestLogRequestsPreservesHTTPFlusher(t *testing.T) {
	logger, _ := requestTestLogger(t)
	flushed := false
	handler := LogRequests(logger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("logged response does not implement http.Flusher")
		}
		flusher.Flush()
		flushed = true
		_, _ = w.Write([]byte("stream"))
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/events", nil))
	if !flushed || !recorder.Flushed || recorder.Body.String() != "stream" {
		t.Fatalf("flushed = %t, recorder.Flushed = %t, body = %q", flushed, recorder.Flushed, recorder.Body.String())
	}
}

// httptest.ResponseRecorder treats the first WriteHeader as final even for
// 103, so record informational responses separately for this test.
type earlyHintsRecorder struct {
	*httptest.ResponseRecorder
	hints int
}

func (w *earlyHintsRecorder) WriteHeader(status int) {
	if status == http.StatusEarlyHints {
		w.hints++
		return
	}
	w.ResponseRecorder.WriteHeader(status)
}

func TestLogRequestsRecordsFinalStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		next   http.HandlerFunc
		status int
		hints  int
	}{
		{"no write", func(http.ResponseWriter, *http.Request) {}, http.StatusOK, 0},
		{"implicit write", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("ok"))
			w.WriteHeader(http.StatusCreated)
		}, http.StatusOK, 0},
		{"explicit write", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
			w.WriteHeader(http.StatusCreated)
		}, http.StatusNoContent, 0},
		{"early hints", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusCreated)
		}, http.StatusCreated, 1},
		{"flush", func(w http.ResponseWriter, _ *http.Request) {
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("Flush() error = %v", err)
			}
			w.WriteHeader(http.StatusCreated)
		}, http.StatusOK, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logger, out := requestTestLogger(t)
			w := &earlyHintsRecorder{ResponseRecorder: httptest.NewRecorder()}
			LogRequests(logger, tc.next).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/private-path", nil))
			if w.Result().StatusCode != tc.status || w.hints != tc.hints {
				t.Errorf("response status = %d, hints = %d; want %d, %d", w.Result().StatusCode, w.hints, tc.status, tc.hints)
			}
			want := fmt.Sprintf(`route="<unmatched>" status=%d `, tc.status)
			if got := out.String(); !strings.Contains(got, want) || strings.Contains(got, "private-path") {
				t.Errorf("log = %q, want %q and no raw path", got, want)
			}
		})
	}
}

// syncBuffer guards a log buffer written by server goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestLogRequestsSupportsProtocolUpgrade(t *testing.T) {
	out := &syncBuffer{}
	cfg := logging.DefaultConfig()
	cfg.Stdout = out
	logger, err := logging.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := logger.Close(); err != nil {
			t.Error(err)
		}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer does not implement http.Hijacker")
			http.Error(w, "upgrade unsupported", http.StatusInternalServerError)
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("Hijack() error = %v", err)
			return
		}
		_, _ = conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nSec-Websocket-Version: 13\r\n\r\n"))
		_ = conn.Close()
	})
	server := httptest.NewServer(LogRequests(logger, mux))
	t.Cleanup(server.Close)

	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	request := "GET /ws HTTP/1.1\r\nHost: " + server.Listener.Addr().String() + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"
	if _, err := conn.Write([]byte(request)); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	response := make([]byte, 128)
	n, err := conn.Read(response)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(response[:n]), "HTTP/1.1 101") {
		t.Fatalf("upgrade response = %q", response[:n])
	}
	// The request is logged after the handler returns, so wait for the line.
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(out.String(), "status=101") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := out.String(); !strings.Contains(got, "route=\"/ws\" status=101") {
		t.Errorf("log = %q, want status=101", got)
	}
}
