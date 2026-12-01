package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/models"
	"github.com/wyrdcoin/backend/internal/services"
)

// Run the production router, middleware, services and repositories over HTTP.
// Seed an authenticated session instead of contacting Discord, and run the
// blockchain client against a local fake so no funds or keys are needed.
func TestIntegrationAuthenticatedTransferWorkflow(t *testing.T) {
	setTestEnv(t)
	const (
		account   = "nano_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpiij4txtdo"
		recipient = "nano_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"
	)
	frontier, cursor, hash := strings.Repeat("A", 64), strings.Repeat("B", 64), strings.Repeat("C", 64)
	signature, work := strings.Repeat("DE", 64), strings.Repeat("01", 8)
	unsigned := blockchain.Block{
		Type: "state", Account: account, Previous: frontier, Representative: account,
		Balance: "60", LinkAsAccount: recipient, Subtype: "send",
	}
	var submissions atomic.Int32
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Action        string           `json:"action"`
			Account       string           `json:"account"`
			Count         string           `json:"count"`
			Head          string           `json:"head"`
			Offset        string           `json:"offset"`
			Source        string           `json:"source"`
			ConfirmedOnly string           `json:"include_only_confirmed"`
			JSON          string           `json:"json_block"`
			Block         blockchain.Block `json:"block"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || r.Method != http.MethodPost {
			t.Errorf("invalid node request: %s (%v)", r.Method, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var reply any
		if req.Account == account {
			switch req.Action {
			case "account_info":
				reply = map[string]string{"frontier": frontier, "balance": "100", "representative": account}
			case "account_balance":
				reply = map[string]string{"balance": "100", "receivable": "40"}
			case "receivable":
				if req.Count == "2" && req.ConfirmedOnly == "true" && req.Source == "true" {
					blocks := map[string]map[string]string{cursor: {"amount": "30"}}
					if req.Offset == "0" {
						blocks[frontier] = map[string]string{"amount": "10", "source": recipient}
					} else if req.Offset != "1" {
						t.Errorf("unexpected incoming offset %q", req.Offset)
					}
					reply = map[string]any{"blocks": blocks}
				}
			case "account_history":
				if req.Count == "1" && req.Head == "" {
					reply = blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{{Account: recipient, Hash: frontier, Amount: "15"}}, Offset: frontier}
				} else if req.Count == "2" && req.Head == frontier {
					reply = blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{
						{Account: recipient, Hash: frontier, Amount: "15"},
						{Account: recipient, Hash: cursor, Amount: "10"},
					}}
				}
			}
		}
		if req.Action == "active_difficulty" {
			reply = map[string]string{"network_minimum": "ffc0000000000000"}
		}
		if req.Action == "process" {
			submissions.Add(1)
			want := unsigned
			want.Signature, want.Work, want.Link = signature, work, recipient
			if req.JSON == "true" && req.Block == want {
				reply = map[string]string{"hash": hash}
			}
		}
		if reply == nil {
			t.Errorf("unexpected node request: %+v", req)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(node.Close)
	t.Setenv("NANO_RPC_URL", node.URL)
	app, err := NewApplication()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeApplication(app) })
	server := httptest.NewServer(app.router)
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = 5 * time.Second
	client.Jar, err = cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, payload string, status int, out any) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost {
			r.Header.Set("Origin", server.URL)
			r.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, status, data)
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				t.Fatalf("decode %s %s response: %v", method, path, err)
			}
		}
	}

	request(http.MethodGet, "/wallet", "", http.StatusUnauthorized, nil)
	user := models.User{DiscordID: "integration-user", NanoAccount: account}
	if err := app.db.Users().CreateUser(t.Context(), &user); err != nil {
		t.Fatal(err)
	}
	store, err := auth.NewSQLiteSessionStore(app.db.Connection().DB())
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Create(models.DiscordUser{DiscordID: user.DiscordID}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client.Jar.SetCookies(origin, []*http.Cookie{{Name: auth.DefaultSessionCookieName, Value: session.SessionToken, Path: "/"}})
	request(http.MethodPost, "/auth/refresh", "", http.StatusOK, nil)

	var wallet struct {
		Accounts []struct{ ID, Balance, Incoming, Total string }
	}
	request(http.MethodGet, "/wallet", "", http.StatusOK, &wallet)
	if len(wallet.Accounts) != 1 || wallet.Accounts[0].ID != account || wallet.Accounts[0].Balance != "100" || wallet.Accounts[0].Incoming != "40" || wallet.Accounts[0].Total != "140" {
		t.Fatalf("wallet overview = %+v", wallet)
	}
	base := "/wallet/" + wallet.Accounts[0].ID
	var incoming struct {
		Account, Next string
		Incoming      []blockchain.IncomingTransfer
	}
	request(http.MethodGet, base+"/incoming?count=101", "", http.StatusBadRequest, nil)
	request(http.MethodGet, base+"/incoming?next=-1", "", http.StatusBadRequest, nil)
	request(http.MethodGet, base+"/incoming?count=1", "", http.StatusOK, &incoming)
	if incoming.Account != account || incoming.Next == "" || len(incoming.Incoming) != 1 || incoming.Incoming[0] != (blockchain.IncomingTransfer{Reference: frontier, Amount: "10", Sender: recipient}) {
		t.Fatalf("first incoming page = %+v", incoming)
	}
	nextIncoming := incoming.Next
	incoming.Incoming = nil
	request(http.MethodGet, base+"/incoming?count=1&next="+url.QueryEscape(nextIncoming), "", http.StatusOK, &incoming)
	if incoming.Next != "" || len(incoming.Incoming) != 1 || incoming.Incoming[0] != (blockchain.IncomingTransfer{Reference: cursor, Amount: "30"}) {
		t.Fatalf("second incoming page = %+v", incoming)
	}
	type historyPage struct {
		Account string
		History []struct{ Account, Amount string }
		Next    string
	}
	var history historyPage
	request(http.MethodGet, base+"/history?count=1", "", http.StatusOK, &history)
	if history.Account != account || len(history.History) != 1 || history.History[0].Account != recipient || history.History[0].Amount != "15" || history.Next != frontier {
		t.Fatalf("wallet history = %+v", history)
	}
	var nextPage historyPage
	request(http.MethodGet, base+"/history?count=2&next="+url.QueryEscape(history.Next), "", http.StatusOK, &nextPage)
	if nextPage.Next != "" || len(nextPage.History) != 1 || nextPage.History[0].Amount != "10" {
		t.Fatalf("last history page = %+v", nextPage)
	}

	// Incoming funds must not cover a send that exceeds the spendable balance.
	request(http.MethodPost, base+"/transfer/prepare", `{"recipient":"`+recipient+`","amount":"120"}`, http.StatusBadRequest, nil)
	var template services.TransferTemplate
	request(http.MethodPost, base+"/transfer/prepare", `{"recipient":"`+recipient+`","amount":"40"}`, http.StatusOK, &template)
	if template.TransferID == "" || template.Block != unsigned || template.WorkRoot != frontier || template.WorkThreshold != "ffc0000000000000" || !template.ExpiresAt.After(time.Now()) || submissions.Load() != 0 {
		t.Fatalf("unexpected transfer template: %+v", template)
	}
	submit := `{"transfer_id":"` + template.TransferID + `","signature":"` + signature + `","work":"` + work + `"}`
	var result struct{ Hash string }
	request(http.MethodPost, base+"/transfer", submit, http.StatusOK, &result)
	if result.Hash != hash {
		t.Fatalf("transfer hash = %q, want %q", result.Hash, hash)
	}
	request(http.MethodPost, base+"/transfer", submit, http.StatusConflict, nil)
	if got := submissions.Load(); got != 1 {
		t.Fatalf("node submissions = %d, want 1", got)
	}
	transactions, err := app.db.Transactions().GetTransactionsByUser(t.Context(), user.ID)
	if err != nil || len(transactions) != 1 || transactions[0].Hash != hash {
		t.Fatalf("recorded transactions = %+v (%v), want exactly one with hash %q", transactions, err, hash)
	}

	// Reuse the pre-logout cookie to check server-side revocation, not just
	// that the browser discarded it.
	active := client.Jar.Cookies(origin)
	if len(active) != 1 || active[0].Name != auth.DefaultSessionCookieName {
		t.Fatal("expected an active session cookie before logout")
	}
	request(http.MethodPost, "/auth/logout", "", http.StatusNoContent, nil)
	client.Jar.SetCookies(origin, active)
	request(http.MethodGet, "/wallet", "", http.StatusUnauthorized, nil)
}
