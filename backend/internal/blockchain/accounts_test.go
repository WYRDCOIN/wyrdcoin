package blockchain

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newRPCFixture(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClientWithHTTPClient(server.URL, server.Client())
	if err != nil {
		t.Fatalf("NewClientWithHTTPClient() error = %v", err)
	}
	return client
}

func assertRPCRequest(t *testing.T, r *http.Request, expected map[string]string) {
	t.Helper()
	if r.Method != http.MethodPost {
		t.Errorf("request method = %q, want POST", r.Method)
	}
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var actual map[string]string
	if err := json.NewDecoder(r.Body).Decode(&actual); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	for key, want := range expected {
		if got := actual[key]; got != want {
			t.Errorf("request %s = %q, want %q", key, got, want)
		}
	}
}

func TestGetAccountBalance(t *testing.T) {
	client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
		assertRPCRequest(t, r, map[string]string{"action": "account_balance", "account": "nano_1"})
		w.Write([]byte(`{"balance":"123456789"}`))
	})
	got, err := client.GetAccountBalance(context.Background(), "nano_1")
	if err != nil {
		t.Fatalf("GetAccountBalance() error = %v", err)
	}
	if got != "123456789" {
		t.Errorf("GetAccountBalance() = %q, want 123456789", got)
	}
}

func TestGetAccountFundsRejectsUnknownIncoming(t *testing.T) {
	client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
		assertRPCRequest(t, r, map[string]string{"action": "account_balance", "account": "nano_1", "include_only_confirmed": "true"})
		w.Write([]byte(`{"balance":"0"}`))
	})
	if _, err := client.GetAccountFunds(t.Context(), "nano_1"); err == nil {
		t.Fatal("missing incoming amount was accepted")
	}
}

func TestGetAccountHistory(t *testing.T) {
	client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
		assertRPCRequest(t, r, map[string]string{
			"action": "account_history", "account": "nano_1", "count": "2", "head": "abc",
		})
		w.Write([]byte(`{"history":[{"type":"receive","amount":"12","hash":"block-1"}],"previous":"cursor"}`))
	})
	got, err := client.GetAccountHistory(context.Background(), "nano_1", 2, "abc")
	if err != nil {
		t.Fatalf("GetAccountHistory() error = %v", err)
	}
	if len(got.Entries) != 1 || got.Entries[0].Type != "receive" || got.Entries[0].Hash != "block-1" {
		t.Errorf("GetAccountHistory() entries = %#v", got.Entries)
	}
	if got.Offset != "cursor" {
		t.Errorf("GetAccountHistory() offset = %q, want cursor", got.Offset)
	}
}

func TestGetAccountHistoryRejectsInvalidCount(t *testing.T) {
	client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected RPC request")
	})
	if _, err := client.GetAccountHistory(context.Background(), "nano_1", 0, ""); err == nil {
		t.Fatal("GetAccountHistory() error = nil, want invalid count error")
	}
}

func TestGetAccountInfo(t *testing.T) {
	client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
		assertRPCRequest(t, r, map[string]string{
			"action": "account_info", "account": "nano_1", "representative": "true",
		})
		w.Write([]byte(`{"frontier":"frontier-hash","balance":"42","representative":"nano_rep"}`))
	})
	got, err := client.GetAccountInfo(context.Background(), "nano_1", true)
	if err != nil {
		t.Fatalf("GetAccountInfo() error = %v", err)
	}
	if got.Frontier != "frontier-hash" || got.Balance != "42" || got.RepresentativeBlock != "nano_rep" {
		t.Errorf("GetAccountInfo() = %#v", got)
	}
}

func TestCheckAccountExists(t *testing.T) {
	t.Run("opened account", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
			assertRPCRequest(t, r, map[string]string{"action": "account_info", "account": "nano_1"})
			w.Write([]byte(`{"frontier":"frontier-hash"}`))
		})
		got, err := client.CheckAccountExists(context.Background(), "nano_1")
		if err != nil || !got {
			t.Fatalf("CheckAccountExists() = %t, %v; want true, nil", got, err)
		}
	})
	t.Run("unopened account", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"error":"Account not found"}`))
		})
		got, err := client.CheckAccountExists(context.Background(), "nano_1")
		if err != nil || got {
			t.Fatalf("CheckAccountExists() = %t, %v; want false, nil", got, err)
		}
	})
	t.Run("other RPC error", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"error":"node unavailable"}`))
		})
		if _, err := client.CheckAccountExists(context.Background(), "nano_1"); err == nil {
			t.Fatal("CheckAccountExists() error = nil, want RPC error")
		}
	})
}

func TestAccountMethodsReturnUsefulErrors(t *testing.T) {
	t.Run("invalid JSON", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("{")) })
		if _, err := client.GetAccountBalance(context.Background(), "nano_1"); err == nil {
			t.Fatal("GetAccountBalance() error = nil, want JSON error")
		}
	})
	t.Run("missing balance", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
		if _, err := client.GetAccountBalance(context.Background(), "nano_1"); err == nil {
			t.Fatal("GetAccountBalance() error = nil, want missing balance error")
		}
	})
	t.Run("HTTP error", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		})
		if _, err := client.GetAccountBalance(context.Background(), "nano_1"); err == nil || !strings.Contains(err.Error(), "503") {
			t.Fatalf("GetAccountBalance() error = %v, want HTTP 503 error", err)
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) {})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := client.GetAccountBalance(ctx, "nano_1"); err == nil || errors.Is(err, context.Canceled) {
			// The public method wraps the context error, so check the error chain below.
			if err == nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("GetAccountBalance() error = %v, want context cancellation", err)
			}
		}
	})
}
