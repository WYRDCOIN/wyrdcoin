package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/models"
	"github.com/wyrdcoin/backend/internal/services"
	"github.com/wyrdcoin/backend/middleware"
)

type walletHandlerWallet struct {
	info    *services.WalletInfo
	history *blockchain.AccountHistory
	err     error
	userID  int64
	count   int
	cursor  string
	call    string
}

func (f *walletHandlerWallet) GetWalletFunds(_ context.Context, userID int64) (services.WalletFunds, error) {
	f.call, f.userID = "info", userID
	if f.info == nil || f.info.AccountInfo == nil {
		return services.WalletFunds{}, errors.New("wallet unavailable")
	}
	return services.WalletFunds{ID: f.info.Account, Balance: f.info.Balance, Incoming: "40", Total: "49"}, f.err
}

func (f *walletHandlerWallet) GetIncoming(context.Context, int64, string, int, uint32) ([]blockchain.IncomingTransfer, error) {
	return nil, f.err
}

func (f *walletHandlerWallet) GetWalletInfo(_ context.Context, userID int64) (*services.WalletInfo, error) {
	f.call, f.userID = "info", userID
	return f.info, f.err
}

func (f *walletHandlerWallet) GetTransactionHistory(_ context.Context, userID int64, count int, cursor string) (*blockchain.AccountHistory, error) {
	f.call, f.userID, f.count, f.cursor = "history", userID, count, cursor
	return f.history, f.err
}

func handlerForEndpoint(handler *WalletHandler, endpoint string) http.HandlerFunc {
	switch endpoint {
	case "overview":
		return handler.Overview
	default:
		return handler.History
	}
}

func withWalletIdentity(store *auth.MemorySessionStore, next http.Handler) http.Handler {
	return middleware.RequireAuth(store, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := middleware.AuthenticatedUser(r.Context()); ok {
			r = r.WithContext(WithWalletUserID(r.Context(), 42))
		}
		next.ServeHTTP(w, r)
	}))
}

func TestWalletHandlerEndpoints(t *testing.T) {
	wallet := &walletHandlerWallet{
		info:    &services.WalletInfo{Account: "nano_test", AccountInfo: &blockchain.AccountInfo{Frontier: "frontier", Balance: "9"}},
		history: &blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{{Hash: "block-a", Type: "receive"}}, Offset: "next-block"},
	}
	handler := NewWalletHandler(wallet)
	discordUser := models.DiscordUser{DiscordID: "discord-42"}
	store := newTestSessionStore(t, discordUser)
	token := createTestSession(t, store, discordUser)
	walletRequestWithSession := func(endpoint string, target string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, target, nil)
		if endpoint == "history" {
			request.SetPathValue("accountId", "nano_test")
		}
		request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: token})
		recorder := httptest.NewRecorder()
		withWalletIdentity(store, http.HandlerFunc(handlerForEndpoint(handler, endpoint))).ServeHTTP(recorder, request)
		return recorder
	}

	overview := walletRequestWithSession("overview", "/wallet")
	if overview.Code != http.StatusOK {
		t.Fatalf("overview status = %d, want 200; body=%s", overview.Code, overview.Body.String())
	}
	var overviewBody struct {
		Accounts []struct {
			ID      string `json:"id"`
			Balance string `json:"balance"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(overview.Body.Bytes(), &overviewBody); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if len(overviewBody.Accounts) != 1 || overviewBody.Accounts[0].ID != "nano_test" || overviewBody.Accounts[0].Balance != "9" || wallet.call != "info" || wallet.userID != 42 {
		t.Errorf("overview response/call = %+v, %q user %d", overviewBody, wallet.call, wallet.userID)
	}

	wallet.history.Entries[0].Account = "nano_recipient"
	wallet.history.Entries[0].Amount = "1000000000000000000000000000000"
	wallet.history.Entries[0].LocalTimestamp = "1710000000"
	wallet.history.Entries[0].Confirmed = "true"
	wallet.history.Entries[0].Work = "ignored-work"
	wallet.history.Entries[0].Hash = "ignored-hash"
	wallet.history.Entries[0].Type = "send"
	wallet.history.Entries[0].Subtype = "send"
	history := walletRequestWithSession("history", "/wallet/nano_test/history?count=7&next=cursor%20x")
	if history.Code != http.StatusOK || wallet.count != 7 || wallet.cursor != "cursor x" || wallet.userID != 42 {
		t.Errorf("history response/call = %d %s; count=%d cursor=%q user=%d", history.Code, history.Body.String(), wallet.count, wallet.cursor, wallet.userID)
	}
	var historyBody struct {
		Account string `json:"account"`
		History []struct {
			Account   string `json:"account"`
			Amount    string `json:"amount"`
			Timestamp string `json:"timestamp"`
			Confirmed string `json:"confirmed"`
		} `json:"history"`
		Next string `json:"next"`
	}
	if err := json.Unmarshal(history.Body.Bytes(), &historyBody); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if historyBody.Account != "nano_test" || len(historyBody.History) != 1 || historyBody.History[0].Account != "nano_recipient" || historyBody.History[0].Amount != "1000000000000000000000000000000" || historyBody.History[0].Timestamp != "1710000000" || historyBody.History[0].Confirmed != "true" || historyBody.Next != "next-block" {
		t.Errorf("history response fields = %+v", historyBody)
	}
	for _, omitted := range []string{`"type"`, `"subtype"`, `"hash"`, `"work"`, `"local_timestamp"`} {
		if strings.Contains(history.Body.String(), omitted) {
			t.Errorf("history response unexpectedly contains %s: %s", omitted, history.Body.String())
		}
	}
}

func TestWalletHandlerHistorySkipsInclusiveCursorBlock(t *testing.T) {
	wallet := &walletHandlerWallet{
		info: &services.WalletInfo{Account: "nano_test", AccountInfo: &blockchain.AccountInfo{Balance: "0"}},
		history: &blockchain.AccountHistory{
			Entries: []blockchain.AccountHistoryEntry{{Hash: "cursor-block"}, {Hash: "older-block"}},
			Offset:  "older-cursor",
		},
	}
	handler := NewWalletHandler(wallet)
	discordUser := models.DiscordUser{DiscordID: "discord-42"}
	store := newTestSessionStore(t, discordUser)
	token := createTestSession(t, store, discordUser)
	request := httptest.NewRequest(http.MethodGet, "/wallet/nano_test/history?next=cursor-block", nil)
	request.SetPathValue("accountId", "nano_test")
	request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: token})
	recorder := httptest.NewRecorder()
	withWalletIdentity(store, http.HandlerFunc(handler.History)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("history status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		History []struct {
			Account   string `json:"account"`
			Amount    string `json:"amount"`
			Timestamp string `json:"timestamp"`
			Confirmed string `json:"confirmed"`
		} `json:"history"`
		Next string `json:"next"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if wallet.cursor != "cursor-block" {
		t.Errorf("cursor sent to service = %q, want cursor-block", wallet.cursor)
	}
	if len(body.History) != 1 || body.Next != "older-cursor" {
		t.Errorf("history page = %+v, want one transaction and next older-cursor", body)
	}
}

func TestWalletHandlerHistoryPaginationValidation(t *testing.T) {
	wallet := &walletHandlerWallet{info: &services.WalletInfo{Account: "nano_test", AccountInfo: &blockchain.AccountInfo{Balance: "0"}}, history: &blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{}}}
	handler := NewWalletHandler(wallet)
	storeUser := models.DiscordUser{DiscordID: "discord-42"}
	store := newTestSessionStore(t, storeUser)
	token := createTestSession(t, store, storeUser)
	wrapped := withWalletIdentity(store, http.HandlerFunc(handler.History))
	for _, count := range []string{"0", "-1", "101", "abc", "1.5"} {
		t.Run(count, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/wallet/nano_test/history?count="+url.QueryEscape(count), nil)
			request.SetPathValue("accountId", "nano_test")
			request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: token})
			recorder := httptest.NewRecorder()
			wrapped.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Errorf("count %q status = %d, want 400", count, recorder.Code)
			}
		})
	}

	request := httptest.NewRequest(http.MethodGet, "/wallet/nano_test/history", nil)
	request.SetPathValue("accountId", "nano_test")
	request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: token})
	recorder := httptest.NewRecorder()
	wrapped.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || wallet.count != defaultWalletHistoryCount {
		t.Errorf("default history response = %d, count passed = %d; want 200 and %d", recorder.Code, wallet.count, defaultWalletHistoryCount)
	}
}

func TestWalletHandlerMethodsAuthAndErrors(t *testing.T) {
	wallet := &walletHandlerWallet{err: errors.New("backend failure")}
	handler := NewWalletHandler(wallet)
	store := newTestSessionStore(t, models.DiscordUser{DiscordID: "discord-42"})
	token := createTestSession(t, store, models.DiscordUser{DiscordID: "discord-42"})
	for _, endpoint := range []struct {
		name string
		h    http.HandlerFunc
	}{
		{name: "overview", h: handler.Overview},
		{name: "history", h: handler.History},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			target := "/wallet/" + endpoint.name
			if endpoint.name == "history" {
				target = "/wallet/nano_test/history"
			}
			wrongMethodRequest := httptest.NewRequest(http.MethodPost, target, nil)
			if endpoint.name == "history" {
				wrongMethodRequest.SetPathValue("accountId", "nano_test")
			}
			wrongMethod := httptest.NewRecorder()
			endpoint.h(wrongMethod, wrongMethodRequest)
			if wrongMethod.Code != http.StatusMethodNotAllowed || wrongMethod.Header().Get("Allow") != http.MethodGet {
				t.Errorf("wrong method response = %d, Allow=%q", wrongMethod.Code, wrongMethod.Header().Get("Allow"))
			}

			unauthorizedRequest := httptest.NewRequest(http.MethodGet, target, nil)
			if endpoint.name == "history" {
				unauthorizedRequest.SetPathValue("accountId", "nano_test")
			}
			unauthorized := httptest.NewRecorder()
			middleware.RequireAuth(store, http.Handler(endpoint.h)).ServeHTTP(unauthorized, unauthorizedRequest)
			if unauthorized.Code != http.StatusUnauthorized {
				t.Errorf("unauthenticated status = %d, want 401", unauthorized.Code)
			}

			request := httptest.NewRequest(http.MethodGet, target, nil)
			if endpoint.name == "history" {
				request.SetPathValue("accountId", "nano_test")
			}
			request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: token})
			recorder := httptest.NewRecorder()
			withWalletIdentity(store, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				endpoint.h(w, r)
			})).ServeHTTP(recorder, request)
			if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), "backend failure") {
				t.Errorf("service error response = %d %s, want safe 500", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestWalletHandlerRequiresPersistentUserContextAndService(t *testing.T) {
	storeUser := models.DiscordUser{DiscordID: "discord-42"}
	store := newTestSessionStore(t, storeUser)
	token := createTestSession(t, store, storeUser)
	handler := NewWalletHandler(&walletHandlerWallet{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/wallet", nil)
	request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: token})
	middleware.RequireAuth(store, http.HandlerFunc(handler.Overview)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("missing application user context status = %d, want 401", recorder.Code)
	}

	unavailable := NewWalletHandler(nil)
	recorder = httptest.NewRecorder()
	unavailable.Overview(recorder, httptest.NewRequest(http.MethodGet, "/wallet", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("unavailable handler status = %d, want 500", recorder.Code)
	}
}

func newTestSessionStore(t *testing.T, user models.DiscordUser) *auth.MemorySessionStore {
	t.Helper()
	store := auth.NewMemorySessionStore()
	if _, err := store.Create(user, time.Hour); err != nil {
		t.Fatalf("create test session: %v", err)
	}
	return store
}

func createTestSession(t *testing.T, store *auth.MemorySessionStore, user models.DiscordUser) string {
	t.Helper()
	created, err := store.Create(user, time.Hour)
	if err != nil {
		t.Fatalf("create test session: %v", err)
	}
	return created.SessionToken
}
