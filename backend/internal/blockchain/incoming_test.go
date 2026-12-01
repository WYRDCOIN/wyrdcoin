package blockchain

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetClaimableAmount(t *testing.T) {
	const account = "wyrd_3xkm8hx881xpnayyzoyy7dwcnjiwp35wshrktmpx79qmp9otew5d3trwtsbs"
	const amount = "9007199254740993"
	reference := strings.Repeat("A", 64)
	for _, tt := range []struct {
		name, recipient, response string
		wantCalls                 int
		unavailable               bool
	}{
		{"confirmed send", account, `{"exists":"1"}`, 2, false},
		{"already claimed or unconfirmed", account, `{"exists":"0"}`, 2, true},
		{"wrong destination", "other", `{"exists":"1"}`, 1, true},
		{"bad node response", account, `{}`, 2, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]string
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["hash"] != reference {
					t.Errorf("unexpected request %v, %v", payload, err)
				}
				switch payload["action"] {
				case "block_info":
					if payload["include_linked_account"] != "true" {
						t.Error("missing destination lookup")
					}
					fmt.Fprintf(w, `{"linked_account":%q,"amount":%q}`, tt.recipient, amount)
				case "receivable_exists":
					if tt.wantCalls == 1 || payload["include_only_confirmed"] != "true" {
						t.Error("unexpected availability check")
					}
					fmt.Fprint(w, tt.response)
				default:
					t.Errorf("unexpected RPC %v", payload)
				}
			}))
			defer server.Close()
			client, err := NewClient(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			got, err := client.GetClaimableAmount(t.Context(), account, reference)
			switch tt.name {
			case "confirmed send":
				if got != amount || err != nil {
					t.Fatalf("amount = %q, %v", got, err)
				}
			default:
				if got != "" || err == nil || errors.Is(err, ErrIncomingUnavailable) != tt.unavailable {
					t.Fatalf("amount = %q, %v", got, err)
				}
			}
		})
	}
}
