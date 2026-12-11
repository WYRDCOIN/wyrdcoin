package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/handlers"
	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/blockchain"
	"github.com/wyrdcoin/backend/internal/models"
	"github.com/wyrdcoin/backend/internal/services"
)

type routeAuthService struct{}
type routeUserResolver struct{}
type routeWalletUsers struct{}
type routeWalletOperations struct{}
type routeTransferOperations struct{}

func (routeWalletUsers) GetUserByID(context.Context, int64) (models.User, error) {
	return models.User{}, nil
}
func (routeWalletUsers) GetUserByDiscordID(_ context.Context, discordID string) (models.User, error) {
	return models.User{ID: 7, DiscordID: discordID}, nil
}
func (routeWalletUsers) CreateUser(context.Context, *models.User) error { return nil }
func (routeWalletUsers) UpdateUser(context.Context, *models.User) error { return nil }

func (routeWalletOperations) GetBalance(_ context.Context, userID int64) (string, error) {
	if userID != 7 {
		return "", errors.New("unexpected user ID")
	}
	return "1", nil
}
func (routeWalletOperations) GetWalletFunds(context.Context, int64) (services.WalletFunds, error) {
	return services.WalletFunds{ID: "nano_route", Balance: "5", Incoming: "0", Total: "5"}, nil
}

func (routeWalletOperations) GetIncoming(context.Context, int64, string, int, uint32) ([]blockchain.IncomingTransfer, error) {
	return nil, nil
}

func (routeWalletOperations) GetWalletInfo(context.Context, int64) (*services.WalletInfo, error) {
	return &services.WalletInfo{Account: "nano_route", AccountInfo: &blockchain.AccountInfo{Frontier: "frontier", Balance: "5"}}, nil
}
func (routeWalletOperations) GetTransactionHistory(context.Context, int64, int, string) (*blockchain.AccountHistory, error) {
	return &blockchain.AccountHistory{Entries: []blockchain.AccountHistoryEntry{}}, nil
}
func (routeTransferOperations) PrepareTransfer(_ context.Context, userID int64, account string, request services.TransferRequest) (*services.TransferTemplate, error) {
	if userID != 7 || account != "nano_route" || request.Amount != "1" {
		return nil, errors.New("unexpected transfer preparation")
	}
	return &services.TransferTemplate{TransferID: "prepared-id", WorkRoot: "frontier", Block: blockchain.Block{Account: account}}, nil
}
func (routeTransferOperations) SubmitPreparedTransfer(_ context.Context, userID int64, account, transferID, signature, work string) (string, error) {
	if userID != 7 || account != "nano_route" || transferID != "prepared-id" || signature != "sig" || work != "work" {
		return "", errors.New("unexpected transfer submission")
	}
	return "transfer-hash", nil
}
func (routeTransferOperations) GetRepresentativeStatus(_ context.Context, userID int64, account string) (*services.RepresentativeStatus, error) {
	if userID != 7 || account != "nano_route" {
		return nil, errors.New("unexpected representative status request")
	}
	return &services.RepresentativeStatus{CurrentRepresentative: "current-rep", DefaultRepresentative: "default-rep", Open: true}, nil
}
func (routeTransferOperations) PrepareRepresentativeChange(_ context.Context, userID int64, account, representative string) (*services.RepresentativeChangeTemplate, error) {
	if userID != 7 || account != "nano_route" || representative != "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3" {
		return nil, errors.New("unexpected representative change preparation")
	}
	return &services.RepresentativeChangeTemplate{ChangeID: "prepared-change", Representative: representative}, nil
}
func (routeTransferOperations) SubmitRepresentativeChange(_ context.Context, userID int64, account, changeID, signature, work string) (string, error) {
	if userID != 7 || account != "nano_route" || changeID != "prepared-change" || signature != "sig" || work != "work" {
		return "", errors.New("unexpected representative change submission")
	}
	return "representative-hash", nil
}

func (routeUserResolver) CreateUserFromDiscord(_ context.Context, discordUser models.DiscordUser) (models.User, error) {
	return models.User{ID: 1, DiscordID: discordUser.DiscordID}, nil
}

type routeAccountUsers struct{}

func (routeAccountUsers) GetUserByID(context.Context, int64) (models.User, error) {
	return models.User{}, nil
}
func (routeAccountUsers) GetUserByDiscordID(_ context.Context, discordID string) (models.User, error) {
	if discordID != "discord-123" {
		return models.User{}, sql.ErrNoRows
	}
	return models.User{ID: 9, DiscordID: discordID, NanoAccount: "wyrd_public"}, nil
}
func (routeAccountUsers) CreateUser(context.Context, *models.User) error { return nil }
func (routeAccountUsers) UpdateUser(context.Context, *models.User) error { return nil }

func (routeAuthService) AuthorizationURL(state string) (string, error) {
	return "https://discord.example/authorize?state=" + state, nil
}

func (routeAuthService) Login(_ context.Context, store auth.SessionStore, _ string, ttl time.Duration, _ ...auth.DiscordUserResolver) (models.DiscordUser, error) {
	return store.Create(models.DiscordUser{DiscordID: "discord-route-user"}, ttl)
}

func TestAuthRoutesDispatchToHandlerAndEnforceMethods(t *testing.T) {
	store := auth.NewMemorySessionStore()
	authHandler := handlers.NewAuthHandler(routeAuthService{}, store, routeUserResolver{})
	mux := SetupRoutesWithAuth(authHandler)

	for _, tc := range []struct {
		path       string
		method     string
		wantStatus int
	}{
		{path: "/auth/login", method: http.MethodGet, wantStatus: http.StatusTemporaryRedirect},
		{path: "/auth/login", method: http.MethodPost, wantStatus: http.StatusMethodNotAllowed},
		{path: "/auth/callback", method: http.MethodGet, wantStatus: http.StatusBadRequest},
		{path: "/auth/callback", method: http.MethodPost, wantStatus: http.StatusMethodNotAllowed},
		{path: "/auth/register", method: http.MethodGet, wantStatus: http.StatusBadRequest},
		{path: "/auth/register", method: http.MethodPost, wantStatus: http.StatusMethodNotAllowed},
		{path: "/auth/logout", method: http.MethodPost, wantStatus: http.StatusUnauthorized},
		{path: "/auth/refresh", method: http.MethodPost, wantStatus: http.StatusUnauthorized},
	} {
		t.Run(tc.path+"/"+tc.method, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
			if recorder.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d; body=%s", recorder.Code, tc.wantStatus, recorder.Body.String())
			}
		})
	}
}

func TestBrowserCallbackRedirectAndLogout(t *testing.T) {
	store := auth.NewMemorySessionStore()
	mux := SetupRoutesWithWallet(handlers.NewAuthHandler(routeAuthService{}, store, routeUserResolver{}),
		handlers.NewWalletHandler(routeWalletOperations{}), store, routeWalletUsers{})
	perform := func(method, path, accept string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Accept", accept)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	login := perform(http.MethodGet, "/auth/login", "text/html", nil)
	cookies := login.Result().Cookies()
	if login.Code != http.StatusTemporaryRedirect || len(cookies) != 1 {
		t.Fatalf("login = %d, cookies %v", login.Code, cookies)
	}
	callback := perform(http.MethodGet, "/auth/callback?code=stub&state="+cookies[0].Value+"&next=https://elsewhere.test/",
		"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8", cookies[0])
	if callback.Code != http.StatusSeeOther || callback.Header().Get("Location") != "/" {
		t.Fatalf("callback = %d, Location %q; want 303 to /", callback.Code, callback.Header().Get("Location"))
	}
	var session *http.Cookie
	for _, cookie := range callback.Result().Cookies() {
		if cookie.Name == auth.DefaultSessionCookieName {
			session = cookie
		}
	}
	if session == nil || !session.HttpOnly || session.Value == "" {
		t.Fatal("callback did not issue an HttpOnly session cookie")
	}
	for _, path := range []string{"/auth/me", "/wallet"} {
		if w := perform(http.MethodGet, path, "application/json", session); w.Code != http.StatusOK {
			t.Errorf("before logout GET %s = %d", path, w.Code)
		}
	}
	if w := perform(http.MethodPost, "/auth/logout", "application/json", session); w.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", w.Code)
	}
	for _, path := range []string{"/auth/me", "/wallet"} {
		if w := perform(http.MethodGet, path, "application/json", session); w.Code != http.StatusUnauthorized {
			t.Errorf("after logout GET %s = %d", path, w.Code)
		}
	}
}

func TestAuthRoutesUnavailableWithoutHandler(t *testing.T) {
	mux := SetupRoutesWithAuth(nil)
	for _, tc := range []struct {
		path   string
		method string
	}{
		{path: "/auth/login", method: http.MethodGet},
		{path: "/auth/callback", method: http.MethodGet},
		{path: "/auth/register", method: http.MethodGet},
		{path: "/auth/logout", method: http.MethodPost},
		{path: "/auth/refresh", method: http.MethodPost},
	} {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
		if recorder.Code != http.StatusServiceUnavailable {
			t.Errorf("%s status = %d, want %d", tc.path, recorder.Code, http.StatusServiceUnavailable)
		}
	}
}

func TestWalletRoutesRequireAuthAndDispatch(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-wallet"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	walletHandler := handlers.NewWalletHandler(routeWalletOperations{})
	mux := SetupRoutesWithWallet(nil, walletHandler, sessions, routeWalletUsers{})
	for _, path := range []string{"/wallet", "/wallet/nano_route/history"} {
		t.Run(path, func(t *testing.T) {
			unauthorized := httptest.NewRecorder()
			mux.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, path, nil))
			if unauthorized.Code != http.StatusUnauthorized {
				t.Errorf("unauthenticated status = %d, want 401", unauthorized.Code)
			}

			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: user.SessionToken})
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK {
				t.Errorf("authenticated status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
			}

			wrongMethod := httptest.NewRecorder()
			mux.ServeHTTP(wrongMethod, httptest.NewRequest(http.MethodPost, path, nil))
			if wrongMethod.Code != http.StatusMethodNotAllowed {
				t.Errorf("POST status = %d, want 405", wrongMethod.Code)
			}
		})
	}
}

func TestWalletHistoryRouteRejectsUnownedAccount(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-wallet"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	mux := SetupRoutesWithWallet(nil, handlers.NewWalletHandler(routeWalletOperations{}), sessions, routeWalletUsers{})
	request := httptest.NewRequest(http.MethodGet, "/wallet/nano_other/history", nil)
	request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: user.SessionToken})
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Errorf("unowned account status = %d, want 404; body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestTransferRoutesRequireAuthAndDispatch(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-wallet"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	mux := SetupRoutesWithTransfers(nil, nil, handlers.NewTransferHandler(routeTransferOperations{}), sessions, routeWalletUsers{})
	preparePath := "/wallet/nano_route/transfer/prepare"
	submitPath := "/wallet/nano_route/transfer"
	prepareBody := `{"recipient":"wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3","amount":"1"}`
	for _, tc := range []struct{ path, body string }{{preparePath, prepareBody}, {submitPath, `{"transfer_id":"prepared-id","signature":"sig","work":"work"}`}} {
		unauthorized := httptest.NewRecorder()
		mux.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
		if unauthorized.Code != http.StatusUnauthorized {
			t.Errorf("%s unauthenticated status = %d, want 401", tc.path, unauthorized.Code)
		}
		request := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: user.SessionToken})
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Errorf("%s authenticated response = %d %s", tc.path, recorder.Code, recorder.Body.String())
		}
	}
	wrongMethod := httptest.NewRecorder()
	mux.ServeHTTP(wrongMethod, httptest.NewRequest(http.MethodGet, submitPath, nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET transfer status = %d, want 405", wrongMethod.Code)
	}
	unconfigured := httptest.NewRecorder()
	SetupRoutesWithTransfers(nil, nil, nil, sessions, routeWalletUsers{}).ServeHTTP(unconfigured, httptest.NewRequest(http.MethodPost, preparePath, nil))
	if unconfigured.Code != http.StatusServiceUnavailable {
		t.Errorf("unconfigured transfer status = %d, want 503", unconfigured.Code)
	}
	unconfiguredRepresentative := httptest.NewRecorder()
	SetupRoutesWithTransfers(nil, nil, nil, sessions, routeWalletUsers{}).ServeHTTP(unconfiguredRepresentative, httptest.NewRequest(http.MethodPost, "/wallet/nano_route/representative/prepare", strings.NewReader(`{"representative":"x"}`)))
	if unconfiguredRepresentative.Code != http.StatusServiceUnavailable {
		t.Errorf("unconfigured representative change status = %d, want 503", unconfiguredRepresentative.Code)
	}
	unconfiguredStatus := httptest.NewRecorder()
	SetupRoutesWithTransfers(nil, nil, nil, sessions, routeWalletUsers{}).ServeHTTP(unconfiguredStatus, httptest.NewRequest(http.MethodGet, "/wallet/nano_route/representative/status", nil))
	if unconfiguredStatus.Code != http.StatusServiceUnavailable {
		t.Errorf("unconfigured representative status = %d, want 503", unconfiguredStatus.Code)
	}
}

func TestRepresentativeChangeRoutesRequireAuthAndDispatch(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-wallet"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := SetupRoutesWithTransfers(nil, nil, handlers.NewTransferHandler(routeTransferOperations{}), sessions, routeWalletUsers{})
	preparePath := "/wallet/nano_route/representative/prepare"
	submitPath := "/wallet/nano_route/representative"
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/wallet/nano_route/representative/status", ""},
		{http.MethodPost, preparePath, `{"representative":"wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"}`},
		{http.MethodPost, submitPath, `{"change_id":"prepared-change","signature":"sig","work":"work"}`},
	} {
		unauthorized := httptest.NewRecorder()
		mux.ServeHTTP(unauthorized, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if unauthorized.Code != http.StatusUnauthorized {
			t.Errorf("%s unauthenticated status = %d, want 401", tc.path, unauthorized.Code)
		}
		request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: user.SessionToken})
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Errorf("%s authenticated response = %d %s", tc.path, response.Code, response.Body.String())
		}
	}
	wrongMethod := httptest.NewRecorder()
	mux.ServeHTTP(wrongMethod, httptest.NewRequest(http.MethodGet, submitPath, nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET representative change status = %d, want 405", wrongMethod.Code)
	}
}

type routeClaimOperations struct{ routeTransferOperations }

func (routeClaimOperations) PrepareClaim(_ context.Context, userID int64, account, reference string) (*services.ClaimTemplate, error) {
	if userID != 7 || account != "nano_route" || reference != strings.Repeat("A", 64) {
		return nil, errors.New("unexpected claim parameters")
	}
	return &services.ClaimTemplate{ClaimID: "prepared-claim"}, nil
}

func (routeClaimOperations) SubmitPreparedClaim(_ context.Context, userID int64, account, claimID, signature, work string) (string, error) {
	if userID != 7 || account != "nano_route" || signature != "sig" || work != "work" {
		return "", errors.New("unexpected claim submission")
	}
	if claimID != "prepared-claim" {
		return "", services.ErrClaimIntentUnavailable
	}
	return strings.Repeat("B", 64), nil
}

func TestClaimRoutesRequireAuthAndDispatch(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-wallet"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := SetupRoutesWithTransfers(nil, nil, handlers.NewTransferHandler(routeClaimOperations{}), sessions, routeWalletUsers{})
	const path = "/wallet/nano_route/claim"
	body := `{"reference":"` + strings.Repeat("A", 64) + `"`
	const submit = `{"claim_id":"prepared-claim","signature":"sig","work":"work"`
	for _, tc := range []struct {
		path, body    string
		authenticated bool
		status        int
	}{
		{path + "/prepare", body + `}`, false, http.StatusUnauthorized},
		{path + "/prepare", body + `}`, true, http.StatusOK},
		{path + "/prepare", body + `,"amount":"40"}`, true, http.StatusBadRequest},
		{path, submit + `}`, false, http.StatusUnauthorized},
		{path, submit + `}`, true, http.StatusOK},
		{path, submit + `,"block":{}}`, true, http.StatusBadRequest},
		{path, `{"claim_id":"used","signature":"sig","work":"work"}`, true, http.StatusConflict},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		if tc.authenticated {
			req.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: user.SessionToken})
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		if response.Code != tc.status {
			t.Errorf("%s: got %d, want %d: %s", tc.path, response.Code, tc.status, response.Body.String())
		}
	}
}

func TestWalletRoutesUnavailableWithoutDependencies(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, nil, nil)
	for _, path := range []string{"/wallet", "/wallet/nano_route/history"} {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusServiceUnavailable {
			t.Errorf("%s status = %d, want 503", path, recorder.Code)
		}
	}
}

func TestProtectedPrefixIsUnavailableUntilConfigured(t *testing.T) {
	mux := SetupRoutesWithAuth(nil)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/protected/resource", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("protected prefix status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}

type routeLiveUpdates struct {
	called  bool
	gotUser int64
}

func (l *routeLiveUpdates) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.called = true
	l.gotUser, _ = handlers.WalletUserID(r.Context())
	w.WriteHeader(http.StatusSwitchingProtocols)
}

func TestLiveUpdatesRouteRequiresAuthAndDispatch(t *testing.T) {
	sessions := auth.NewMemorySessionStore()
	user, err := sessions.Create(models.DiscordUser{DiscordID: "discord-ws"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	live := &routeLiveUpdates{}
	mux := SetupRoutesWithLiveUpdates(nil, nil, nil, nil, live, sessions, routeWalletUsers{})

	unauthorized := httptest.NewRecorder()
	mux.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/ws", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated status = %d, want 401", unauthorized.Code)
	}
	if live.called {
		t.Error("live updates handler ran without authentication")
	}

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: user.SessionToken})
	mux.ServeHTTP(httptest.NewRecorder(), request)
	if !live.called || live.gotUser != 7 {
		t.Errorf("live updates dispatch = called:%v user:%d, want called:true user:7", live.called, live.gotUser)
	}
}

func TestLiveUpdatesRouteUnavailableWithoutHandler(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, nil, auth.NewMemorySessionStore())
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/ws", nil))
	if recorder.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", recorder.Code)
	}
}

func TestUserAccountRouteIsPublic(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, nil, auth.NewMemorySessionStore(), routeAccountUsers{})
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/users/discord-123/account", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", recorder.Code, recorder.Body.String())
	}
	var got map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["account"] != "wyrd_public" {
		t.Errorf("response = %v, want only account wyrd_public", got)
	}

	wrongMethod := httptest.NewRecorder()
	mux.ServeHTTP(wrongMethod, httptest.NewRequest(http.MethodPost, "/users/discord-123/account", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", wrongMethod.Code)
	}
}

func TestUserAccountRouteUnavailableWithoutUserStore(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, nil, auth.NewMemorySessionStore())
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/users/discord-123/account", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", recorder.Code)
	}
}

func TestUserBalanceRouteIsPublic(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, handlers.NewWalletHandler(routeWalletOperations{}), auth.NewMemorySessionStore(), routeAccountUsers{})
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/users/discord-123/balance", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", recorder.Code, recorder.Body.String())
	}
	var got map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"account": "wyrd_public", "balance": "5", "incoming": "0", "total": "5"}
	if len(got) != len(want) {
		t.Fatalf("response keys = %v, want %v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("response[%q] = %q, want %q", key, got[key], value)
		}
	}

	wrongMethod := httptest.NewRecorder()
	mux.ServeHTTP(wrongMethod, httptest.NewRequest(http.MethodPost, "/users/discord-123/balance", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", wrongMethod.Code)
	}
}

func TestUserBalanceRouteRequiresWalletHandler(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, nil, auth.NewMemorySessionStore(), routeAccountUsers{})
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/users/discord-123/balance", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", recorder.Code)
	}
}

func TestUserBalanceRouteUnavailableWithoutUserStore(t *testing.T) {
	mux := SetupRoutesWithWallet(nil, handlers.NewWalletHandler(routeWalletOperations{}), auth.NewMemorySessionStore())
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/users/discord-123/balance", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", recorder.Code)
	}
}
