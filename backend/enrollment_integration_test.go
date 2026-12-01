package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/models"
	"github.com/wyrdcoin/backend/internal/services"
)

func TestIntegrationWalletEnrollment(t *testing.T) {
	setTestEnv(t)
	app, err := NewApplication()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeApplication(app) })
	database := app.db.Connection().DB()
	store, err := auth.NewSQLiteSessionStore(database)
	if err != nil {
		t.Fatal(err)
	}
	createUser := func(discordID, account string) (int64, *http.Cookie) {
		t.Helper()
		user := models.User{DiscordID: discordID, NanoAccount: account}
		if err := app.db.Users().CreateUser(t.Context(), &user); err != nil {
			t.Fatal(err)
		}
		session, err := store.Create(models.DiscordUser{DiscordID: discordID}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return user.ID, &http.Cookie{Name: auth.DefaultSessionCookieName, Value: session.SessionToken}
	}
	userID, cookie := createUser("enrollment-user", "")
	otherID, otherCookie := createUser("other-user", "")
	_, legacyCookie := createUser("legacy-user", "existing-account")
	const path = "/wallet/enrollment"
	testRequest := func(method, path, origin string, cookie *http.Cookie, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://wallet.test"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		if want < 300 && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("enrollment responses must not be cached")
		}
		return w
	}
	const preferencesPath = "/wallet/preferences"
	getPreference := func(cookie *http.Cookie, want string) {
		t.Helper()
		response := testRequest(http.MethodGet, preferencesPath, "", cookie, "", http.StatusOK)
		if got := strings.TrimSpace(response.Body.String()); got != want {
			t.Fatalf("wallet preference = %s, want %s", got, want)
		}
	}
	testRequest(http.MethodGet, preferencesPath, "", nil, "", http.StatusUnauthorized)
	testRequest(http.MethodPut, preferencesPath, "https://other.test", cookie, `{"auto_claim":true}`, http.StatusForbidden)
	for _, invalid := range []string{`{}`, `{"auto_claim":null}`, `{"auto_claim":"yes"}`, `{"auto_claim":true,"user_id":7}`} {
		testRequest(http.MethodPut, preferencesPath, "https://wallet.test", cookie, invalid, http.StatusBadRequest)
	}
	getPreference(cookie, `{"auto_claim":false}`)
	testRequest(http.MethodPut, preferencesPath, "https://wallet.test", cookie, `{"auto_claim":true}`, http.StatusNoContent)
	getPreference(cookie, `{"auto_claim":true}`)
	getPreference(otherCookie, `{"auto_claim":false}`)
	testRequest(http.MethodPut, preferencesPath, "https://wallet.test", cookie, `{"auto_claim":false}`, http.StatusNoContent)
	getPreference(cookie, `{"auto_claim":false}`)

	getStatus := func(cookie *http.Cookie) services.EnrollmentStatus {
		t.Helper()
		w := testRequest(http.MethodGet, path, "", cookie, "", http.StatusOK)
		var status services.EnrollmentStatus
		if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		return status
	}
	issue := func(cookie *http.Cookie) services.EnrollmentChallenge {
		t.Helper()
		w := testRequest(http.MethodPost, path+"/challenge", "https://wallet.test", cookie, "", http.StatusOK)
		var response services.EnrollmentChallenge
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		data, err := base64.StdEncoding.DecodeString(response.Challenge)
		if err != nil || len(data) != 32 || time.Until(response.ExpiresAt) <= 0 || time.Until(response.ExpiresAt) > 5*time.Minute {
			t.Fatalf("invalid new enrollment challenge: %+v", response)
		}
		return response
	}
	setChallenge := func(userID int64, challenge []byte, expiry time.Time) {
		t.Helper()
		if _, err := database.Exec(`UPDATE wallet_enrollment_challenges SET challenge = ?, expires_at = ? WHERE user_id = ?`,
			challenge, expiry.Unix(), userID); err != nil {
			t.Fatal(err)
		}
	}
	encode := func(request services.EnrollmentRequest) string {
		t.Helper()
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	// Public synthetic vector emitted by frontend/public/wallet-signing.mjs
	// using the test key 0..31 and 32 challenge bytes set to 0x42.
	challenge := bytes.Repeat([]byte{0x42}, 32)
	request := services.EnrollmentRequest{
		AccountID: "wyrd_3xkm8hx881xpnayyzoyy7dwcnjiwp35wshrktmpx79qmp9otew5d3trwtsbs",
		Challenge: base64.StdEncoding.EncodeToString(challenge),
		Proof:     "KX4XVE036FfbOa2+S4ucGfStpWXfBaLdd0BFt3wGOJFLE/xfsSnBWEXAIKlq6xqzPpWycjINmU8qwqaiKqxNAQ==",
		EncryptedKey: services.EncryptedWalletKey{
			Version: 1, Salt: "AAECAwQFBgcICQoLDA0ODw==", Nonce: "EBESExQVFhcYGRob",
			Ciphertext: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 48)),
		},
	}
	post := func(cookie *http.Cookie, body string, status int) {
		t.Helper()
		testRequest(http.MethodPost, path, "https://wallet.test", cookie, body, status)
	}

	testRequest(http.MethodGet, path, "", nil, "", http.StatusUnauthorized)
	testRequest(http.MethodPost, path+"/challenge", "https://other.test", cookie, "", http.StatusForbidden)
	testRequest(http.MethodPost, path, "https://other.test", cookie, encode(request), http.StatusForbidden)
	testRequest(http.MethodPost, path+"/challenge", "https://wallet.test", legacyCookie, "", http.StatusConflict)
	if status := getStatus(legacyCookie); status.AccountID != "existing-account" || status.EncryptedKey != nil {
		t.Fatalf("legacy account status = %+v", status)
	}
	if status := getStatus(cookie); status.AccountID != "" || status.EncryptedKey != nil {
		t.Fatalf("new user status = %+v", status)
	}
	first, second := issue(cookie), issue(cookie)
	if first.Challenge == second.Challenge {
		t.Fatal("reissued challenge did not change")
	}
	issue(otherCookie)
	post(cookie, encode(request), http.StatusConflict)
	setChallenge(userID, challenge, time.Now().Add(-time.Minute))
	post(cookie, encode(request), http.StatusConflict)
	setChallenge(userID, challenge, time.Now().Add(time.Minute))
	post(otherCookie, encode(request), http.StatusConflict)

	bad := request
	bad.Proof = base64.StdEncoding.EncodeToString(make([]byte, 64))
	post(cookie, encode(bad), http.StatusBadRequest)
	bad = request
	bad.EncryptedKey.Version++
	post(cookie, encode(bad), http.StatusBadRequest)
	post(cookie, `{"passphrase":"not accepted"}`, http.StatusBadRequest)

	if _, err := database.Exec(`CREATE TRIGGER reject_backup BEFORE INSERT ON wallet_key_backups
		BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	post(cookie, encode(request), http.StatusInternalServerError)
	if status := getStatus(cookie); status.AccountID != "" || status.EncryptedKey != nil {
		t.Fatalf("failed backup insert did not roll back: %+v", status)
	}
	if _, err := database.Exec(`DROP TRIGGER reject_backup`); err != nil {
		t.Fatal(err)
	}
	post(cookie, encode(request), http.StatusNoContent)
	if status := getStatus(cookie); status.AccountID != request.AccountID || status.EncryptedKey == nil || *status.EncryptedKey != request.EncryptedKey {
		t.Fatalf("wrong stored account or backup: %+v", status)
	}
	post(cookie, encode(request), http.StatusConflict)
	testRequest(http.MethodPost, path+"/challenge", "https://wallet.test", cookie, "", http.StatusConflict)
	setChallenge(otherID, challenge, time.Now().Add(time.Minute))
	post(otherCookie, encode(request), http.StatusConflict)
	if status := getStatus(otherCookie); status.AccountID != "" || status.EncryptedKey != nil {
		t.Fatalf("unrelated user obtained account or backup: %+v", status)
	}
}
