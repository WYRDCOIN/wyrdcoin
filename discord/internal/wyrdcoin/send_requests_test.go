package wyrdcoin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPClientWatchSendRequestSSE(t *testing.T) {
	registered := make(chan struct{})
	finish := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/send-requests/0123456789abcdef/events" {
			t.Errorf("request = %s %s, want GET send request SSE endpoint", r.Method, r.URL.Path)
		}
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("Accept = %q, want text/event-stream", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		close(registered)
		<-finish
		_, _ = w.Write([]byte("event: submitted\ndata: {\"status\":\"submitted\"}\n\n"))
		w.(http.Flusher).Flush()
	}))
	defer server.Close()
	client, err := NewHTTPClient(server.URL+"/api", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	statuses, err := client.WatchSendRequest(ctx, "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-registered:
	case <-time.After(time.Second):
		t.Fatal("watcher request was not established")
	}
	close(finish)
	select {
	case status, open := <-statuses:
		if !open || status != "submitted" {
			t.Fatalf("status/open = %q/%v, want submitted/true", status, open)
		}
	case <-time.After(time.Second):
		t.Fatal("no terminal SSE event received")
	}
}
