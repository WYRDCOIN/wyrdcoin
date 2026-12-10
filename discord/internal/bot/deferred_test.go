package bot

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

type deferredFakeCommand struct {
	final  Response
	public bool
}

func (*deferredFakeCommand) Name() string        { return "deferred" }
func (*deferredFakeCommand) Description() string { return "deferred test" }
func (*deferredFakeCommand) Execute(context.Context, Invocation) (Response, error) {
	return Response{}, nil
}
func (c *deferredFakeCommand) Begin(context.Context, Invocation) (*DeferredExecution, error) {
	return &DeferredExecution{
		Initial: Response{Content: "private link", Ephemeral: true},
		Wait:    func(context.Context) (Response, bool, error) { return c.final, c.public, nil },
	}, nil
}

func TestDeferredInteractionPublishesPublicSuccessAfterEphemeralDefer(t *testing.T) {
	oldBase := restBaseURL
	defer func() { restBaseURL = oldBase }()
	var mu sync.Mutex
	var methods []string
	completed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods = append(methods, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "POST /interactions/i/t/callback":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			data, _ := payload["data"].(map[string]any)
			if payload["type"] != float64(5) || data["flags"] != float64(64) {
				t.Errorf("defer payload = %#v, want type 5 and ephemeral flag 64", payload)
			}
			w.WriteHeader(http.StatusNoContent)
		case "PATCH /webhooks/a/t/messages/@original":
			body, _ := io.ReadAll(r.Body)
			var payload map[string]string
			_ = json.Unmarshal(body, &payload)
			if payload["content"] != "private link" {
				t.Errorf("initial edit = %q, want private link", payload["content"])
			}
			w.WriteHeader(http.StatusOK)
		case "POST /webhooks/a/t":
			body, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			if payload["content"] != "submitted" || payload["flags"] != nil {
				t.Errorf("public follow-up payload = %#v", payload)
			}
			w.WriteHeader(http.StatusOK)
		case "DELETE /webhooks/a/t/messages/@original":
			w.WriteHeader(http.StatusNoContent)
			close(completed)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	restBaseURL = server.URL
	registry := NewRegistry()
	registry.Register(&deferredFakeCommand{final: Response{Content: "submitted"}, public: true})
	b := &Bot{registry: registry, log: testLogger(), rest: &restClient{token: "token", http: server.Client()}}
	b.handleInteraction([]byte(`{"id":"i","application_id":"a","token":"t","user":{"id":"u"},"data":{"name":"deferred"}}`))
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("deferred lifecycle did not complete")
	}
	mu.Lock()
	got := append([]string(nil), methods...)
	mu.Unlock()
	want := []string{"POST /interactions/i/t/callback", "PATCH /webhooks/a/t/messages/@original", "POST /webhooks/a/t", "DELETE /webhooks/a/t/messages/@original"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request sequence = %v, want %v", got, want)
	}
}

func TestDeferredInteractionKeepsFailureEphemeral(t *testing.T) {
	oldBase := restBaseURL
	defer func() { restBaseURL = oldBase }()
	var mu sync.Mutex
	var methods []string
	completed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods = append(methods, r.Method)
		mu.Unlock()
		if r.Method == http.MethodPatch {
			body, _ := io.ReadAll(r.Body)
			var payload map[string]string
			_ = json.Unmarshal(body, &payload)
			if payload["content"] == "rejected privately" {
				close(completed)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	restBaseURL = server.URL
	registry := NewRegistry()
	registry.Register(&deferredFakeCommand{final: Response{Content: "rejected privately", Ephemeral: true}, public: false})
	b := &Bot{registry: registry, log: testLogger(), rest: &restClient{token: "token", http: server.Client()}}
	b.handleInteraction([]byte(`{"id":"i","application_id":"a","token":"t","user":{"id":"u"},"data":{"name":"deferred"}}`))
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("private failure response was not applied")
	}
	mu.Lock()
	got := append([]string(nil), methods...)
	mu.Unlock()
	if !reflect.DeepEqual(got, []string{http.MethodPost, http.MethodPatch, http.MethodPatch}) {
		t.Errorf("methods = %v, want defer and two private edits", got)
	}
}

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(discard{}, nil)) }
