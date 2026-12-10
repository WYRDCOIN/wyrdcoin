package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wyrdcoin/backend/internal/models"
)

type fakeUserLookup struct {
	user models.User
	err  error
}

func (f fakeUserLookup) GetUserByDiscordID(context.Context, string) (models.User, error) {
	if f.err != nil {
		return models.User{}, f.err
	}
	return f.user, nil
}

func TestUserHandlerAccountAddress(t *testing.T) {
	handler := NewUserHandler(fakeUserLookup{user: models.User{ID: 3, DiscordID: "123", NanoAccount: "wyrd_account"}})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/users/123/account", nil)
	request.SetPathValue("discordId", "123")
	handler.AccountAddress(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", recorder.Header().Get("Cache-Control"))
	}
	var got map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["account"] != "wyrd_account" {
		t.Errorf("response = %v, want only account wyrd_account", got)
	}
}

func TestUserHandlerAccountAddressErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		lookup UserLookup
		status int
	}{
		{"missing user", fakeUserLookup{err: sql.ErrNoRows}, http.StatusNotFound},
		{"no account", fakeUserLookup{user: models.User{ID: 1, DiscordID: "123"}}, http.StatusNotFound},
		{"blank account", fakeUserLookup{user: models.User{NanoAccount: "   "}}, http.StatusNotFound},
		{"store failure", fakeUserLookup{err: errors.New("database unavailable")}, http.StatusInternalServerError},
		{"unconfigured store", nil, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/users/123/account", nil)
			request.SetPathValue("discordId", "123")
			recorder := httptest.NewRecorder()
			NewUserHandler(tc.lookup).AccountAddress(recorder, request)
			if recorder.Code != tc.status {
				t.Errorf("status = %d, want %d; body = %s", recorder.Code, tc.status, recorder.Body.String())
			}
			if tc.status == http.StatusInternalServerError && recorder.Body.String() != `{"message":"Internal Server Error"}`+"\n" {
				t.Errorf("body = %s, want a generic message without internal details", recorder.Body.String())
			}
		})
	}
}

func TestUserHandlerAccountAddressRejectsOtherMethods(t *testing.T) {
	recorder := httptest.NewRecorder()
	NewUserHandler(fakeUserLookup{}).AccountAddress(recorder, httptest.NewRequest(http.MethodPost, "/users/123/account", nil))
	if recorder.Code != http.StatusMethodNotAllowed || recorder.Header().Get("Allow") != http.MethodGet {
		t.Errorf("status = %d (Allow: %s), want 405 with Allow: GET", recorder.Code, recorder.Header().Get("Allow"))
	}
}