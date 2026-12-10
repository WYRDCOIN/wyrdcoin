package wyrdcoin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func balanceResponse(t *testing.T, account, balance, incoming, total string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/balance"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"account":"` + account + `","balance":"` + balance + `","incoming":"` + incoming + `","total":"` + total + `"}`))
		case strings.HasSuffix(r.URL.Path, "/account"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"account":"` + account + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestHTTPClientImplementsClient(t *testing.T) {
	c, err := NewHTTPClient("http://backend.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	var _ Client = c
}

func TestNewHTTPClientRejectsInvalidBaseURL(t *testing.T) {
	for _, base := range []string{"", "   ", "not a url", "://missing"} {
		if _, err := NewHTTPClient(base, nil); err == nil {
			t.Errorf("NewHTTPClient(%q) succeeded, want error", base)
		}
	}
}

func TestHTTPClientGetUserBalance(t *testing.T) {
	srv := balanceResponse(t, "wyrd_public", "1000000000000000000000000000000", "40", "1000000000000000000000000000040")
	defer srv.Close()

	c, err := NewHTTPClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.GetUserBalance(context.Background(), "123456789")
	if err != nil {
		t.Fatal(err)
	}
	want := UserBalance{
		AccountID: "wyrd_public",
		Balance:   "1000000000000000000000000000000",
		Incoming:  "40",
		Total:     "1000000000000000000000000000040",
	}
	if got != want {
		t.Errorf("GetUserBalance() = %+v, want %+v", got, want)
	}
}

func TestHTTPClientResolveAccount(t *testing.T) {
	srv := balanceResponse(t, "wyrd_public", "0", "0", "0")
	defer srv.Close()

	c, err := NewHTTPClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.ResolveAccount(context.Background(), "123456789")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "wyrd_public" {
		t.Errorf("ResolveAccount() = %+v, want account wyrd_public", got)
	}
}

func TestHTTPClientNotFoundMapsToErrUserNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"user not found"}`))
	}))
	defer srv.Close()

	c, _ := NewHTTPClient(srv.URL, nil)
	if _, err := c.GetUserBalance(context.Background(), "nobody"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("GetUserBalance err = %v, want ErrUserNotFound", err)
	}
	if _, err := c.ResolveAccount(context.Background(), "nobody"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("ResolveAccount err = %v, want ErrUserNotFound", err)
	}
}

func TestHTTPClientRejectsMalformedResponses(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantSub string
	}{
		{"missing account", `{"balance":"1","incoming":"0","total":"1"}`, "missing an account"},
		{"non-numeric balance", `{"account":"wyrd_public","balance":"1.5","incoming":"0","total":"1.5"}`, "invalid balance"},
		{"negative balance", `{"account":"wyrd_public","balance":"-1","incoming":"0","total":"-1"}`, "invalid balance"},
		{"empty incoming", `{"account":"wyrd_public","balance":"1","incoming":"","total":"1"}`, "invalid incoming"},
		{"total mismatch", `{"account":"wyrd_public","balance":"1","incoming":"0","total":"2"}`, "total does not match"},
		{"not json", `oops`, "decode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c, _ := NewHTTPClient(srv.URL, nil)
			_, err := c.GetUserBalance(context.Background(), "user")
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("err = %v, want one containing %q", err, tc.wantSub)
			}
		})
	}
}

func TestHTTPClientServerErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"Internal Server Error"}`))
	}))
	defer srv.Close()

	c, _ := NewHTTPClient(srv.URL, nil)
	_, err := c.GetUserBalance(context.Background(), "user")
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("err = %v, want a 500 status error", err)
	}
}

func TestHTTPClientRequiresDiscordUserID(t *testing.T) {
	c, _ := NewHTTPClient("http://backend.example", nil)
	if _, err := c.GetUserBalance(context.Background(), "  "); err == nil {
		t.Error("GetUserBalance with blank ID succeeded, want error")
	}
	if _, err := c.ResolveAccount(context.Background(), ""); err == nil {
		t.Error("ResolveAccount with blank ID succeeded, want error")
	}
}

func TestHTTPClientCreateSendIntentNotImplemented(t *testing.T) {
	c, _ := NewHTTPClient("http://backend.example", nil)
	if _, err := c.CreateSendIntent(context.Background(), "user", SendRequest{Recipient: "x", Amount: "1"}); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("CreateSendIntent err = %v, want ErrNotImplemented", err)
	}
}
