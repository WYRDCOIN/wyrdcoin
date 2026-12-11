package bot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRespondToInteractionUsesInitialCallback(t *testing.T) {
	oldBase := restBaseURL
	defer func() { restBaseURL = oldBase }()

	for _, tc := range []struct {
		name      string
		ephemeral bool
	}{
		{name: "public"},
		{name: "ephemeral", ephemeral: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/interactions/interaction-id/interaction-token/callback" {
					t.Errorf("request = %s %s, want POST interaction callback", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Bot test-token" {
					t.Errorf("Authorization = %q, want bot authorization", got)
				}
				var payload struct {
					Type int `json:"type"`
					Data struct {
						Content string `json:"content"`
						Flags   int    `json:"flags"`
					} `json:"data"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Errorf("decode payload: %v", err)
				}
				if payload.Type != 4 || payload.Data.Content != "hello" {
					t.Errorf("payload = %#v, want type 4 content hello", payload)
				}
				wantFlags := 0
				if tc.ephemeral {
					wantFlags = 64
				}
				if payload.Data.Flags != wantFlags {
					t.Errorf("flags = %d, want %d", payload.Data.Flags, wantFlags)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(server.Close)
			restBaseURL = server.URL
			client := &restClient{token: "test-token", http: server.Client()}
			inv := Invocation{InteractionID: "interaction-id", Token: "interaction-token"}
			if err := client.respondToInteraction(context.Background(), inv, Response{Content: "hello", Ephemeral: tc.ephemeral}); err != nil {
				t.Fatalf("respondToInteraction: %v", err)
			}
		})
	}
}
