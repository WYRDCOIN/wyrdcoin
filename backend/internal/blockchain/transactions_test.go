package blockchain

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestSendTransaction(t *testing.T) {
	block := Block{
		Type: "state", Account: "nano_1", Previous: "prev", Representative: "nano_rep",
		Balance: "12", Link: "link", Signature: "signature", Work: "work", Subtype: "send",
	}
	client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Action    string `json:"action"`
			JSONBlock string `json:"json_block"`
			Block     Block  `json:"block"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode process request: %v", err)
		}
		if request.Action != "process" || request.JSONBlock != "true" || request.Block != block {
			t.Errorf("process request = %#v", request)
		}
		w.Write([]byte(`{"hash":"block-hash"}`))
	})

	got, err := client.SendTransaction(context.Background(), block)
	if err != nil {
		t.Fatalf("SendTransaction() error = %v", err)
	}
	if got != "block-hash" {
		t.Errorf("SendTransaction() = %q, want block-hash", got)
	}
}

func TestSendTransactionRequiresBlockFields(t *testing.T) {
	client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected RPC request")
	})
	valid := Block{Account: "nano_1", Signature: "signature", Work: "work"}
	cases := []struct {
		name  string
		block Block
	}{
		{name: "account", block: Block{Signature: valid.Signature, Work: valid.Work}},
		{name: "signature", block: Block{Account: valid.Account, Work: valid.Work}},
		{name: "work", block: Block{Account: valid.Account, Signature: valid.Signature}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := client.SendTransaction(context.Background(), tt.block); err == nil {
				t.Fatal("SendTransaction() error = nil, want validation error")
			}
		})
	}
}

func TestSendTransactionErrors(t *testing.T) {
	t.Run("missing hash", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
		if _, err := client.SendTransaction(context.Background(), Block{Account: "a", Signature: "s", Work: "w"}); err == nil {
			t.Fatal("SendTransaction() error = nil, want missing hash error")
		}
	})
	t.Run("RPC error", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"error":"invalid work"}`)) })
		_, err := client.SendTransaction(context.Background(), Block{Account: "a", Signature: "s", Work: "w"})
		var rpcErr *RPCError
		if !errors.As(err, &rpcErr) {
			t.Fatalf("SendTransaction() error = %v, want wrapped RPCError", err)
		}
	})
}

func TestGetTransactionStatus(t *testing.T) {
	t.Run("confirmed", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
			assertRPCRequest(t, r, map[string]string{"action": "block_confirmed", "hash": "block-hash"})
			w.Write([]byte(`{"confirmed":true}`))
		})
		got, err := client.GetTransactionStatus(context.Background(), "block-hash")
		if err != nil {
			t.Fatalf("GetTransactionStatus() error = %v", err)
		}
		if got.Hash != "block-hash" || got.Confirmed == nil || !*got.Confirmed {
			t.Errorf("GetTransactionStatus() = %#v, want confirmed block", got)
		}
	})
	t.Run("unconfirmed", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"confirmed":false}`)) })
		got, err := client.GetTransactionStatus(context.Background(), "block-hash")
		if err != nil || got.Confirmed == nil || *got.Confirmed {
			t.Fatalf("GetTransactionStatus() = %#v, %v; want unconfirmed", got, err)
		}
	})
	t.Run("unknown block", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"error":"Block not found"}`)) })
		got, err := client.GetTransactionStatus(context.Background(), "unknown")
		if err != nil || got.Hash != "unknown" || got.Confirmed != nil {
			t.Fatalf("GetTransactionStatus() = %#v, %v; want unknown status", got, err)
		}
	})
	t.Run("empty hash", func(t *testing.T) {
		client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC request") })
		if _, err := client.GetTransactionStatus(context.Background(), ""); err == nil {
			t.Fatal("GetTransactionStatus() error = nil, want validation error")
		}
	})
}

func TestGetBlock(t *testing.T) {
	client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
		assertRPCRequest(t, r, map[string]string{"action": "block_info", "json_block": "true", "hash": "block-hash"})
		w.Write([]byte(`{"contents":{"type":"state","account":"nano_1","balance":"42","subtype":"receive"}}`))
	})
	got, err := client.GetBlock(context.Background(), "block-hash")
	if err != nil {
		t.Fatalf("GetBlock() error = %v", err)
	}
	if got.Type != "state" || got.Account != "nano_1" || got.Balance != "42" || got.Subtype != "receive" {
		t.Errorf("GetBlock() = %#v", got)
	}
}

func TestGetBlockErrors(t *testing.T) {
	t.Run("empty hash", func(t *testing.T) {
		client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC request") })
		if _, err := client.GetBlock(context.Background(), ""); err == nil {
			t.Fatal("GetBlock() error = nil, want validation error")
		}
	})
	t.Run("missing contents", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
		if _, err := client.GetBlock(context.Background(), "hash"); err == nil {
			t.Fatal("GetBlock() error = nil, want missing contents error")
		}
	})
	t.Run("RPC error", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"error":"node unavailable"}`)) })
		if _, err := client.GetBlock(context.Background(), "hash"); err == nil || !strings.Contains(err.Error(), "node unavailable") {
			t.Fatalf("GetBlock() error = %v, want RPC error", err)
		}
	})
}

func TestVerifyBlock(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"contents":{"type":"state"}}`)) })
		got, err := client.VerifyBlock(context.Background(), "hash")
		if err != nil || !got {
			t.Fatalf("VerifyBlock() = %t, %v; want true, nil", got, err)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"error":"Block not found"}`)) })
		got, err := client.VerifyBlock(context.Background(), "hash")
		if err != nil || got {
			t.Fatalf("VerifyBlock() = %t, %v; want false, nil", got, err)
		}
	})
	t.Run("other RPC error", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"error":"node unavailable"}`)) })
		if _, err := client.VerifyBlock(context.Background(), "hash"); err == nil {
			t.Fatal("VerifyBlock() error = nil, want RPC error")
		}
	})
	t.Run("empty hash", func(t *testing.T) {
		client := newRPCFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC request") })
		if _, err := client.VerifyBlock(context.Background(), ""); err == nil {
			t.Fatal("VerifyBlock() error = nil, want validation error")
		}
	})
}
