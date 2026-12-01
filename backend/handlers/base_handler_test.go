package handlers

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"testing"

	apperrors "github.com/wyrdcoin/backend/internal/errors"
)

func TestBaseHandlerWriteJSON(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		value      any
		wantStatus int
		wantBody   string
	}{
		{
			name:   "object response",
			status: http.StatusCreated,
			value: struct {
				Name string `json:"name"`
			}{Name: "wallet"},
			wantStatus: http.StatusCreated,
			wantBody:   `{"name":"wallet"}`,
		},
		{
			name:       "nil response",
			status:     http.StatusNoContent,
			value:      nil,
			wantStatus: http.StatusNoContent,
			wantBody:   "null",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			(BaseHandler{}).WriteJSON(recorder, tt.status, tt.value)

			if recorder.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}
			if got := recorder.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			var got any
			if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
				t.Fatalf("response is not valid JSON: %v", err)
			}
			var want any
			if err := json.Unmarshal([]byte(tt.wantBody), &want); err != nil {
				t.Fatalf("invalid test JSON: %v", err)
			}
			if recorder.Body.String() != tt.wantBody+"\n" {
				t.Errorf("body = %q, want %q", recorder.Body.String(), tt.wantBody+"\n")
			}
		})
	}
}

func TestBaseHandlerWriteError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "application error",
			err:        apperrors.New("invalid request", http.StatusBadRequest),
			wantStatus: http.StatusBadRequest,
			wantMsg:    "invalid request",
		},
		{
			name:       "unknown error does not leak details",
			err:        stderrors.New("private database detail"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    http.StatusText(http.StatusInternalServerError),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			(BaseHandler{}).WriteError(recorder, tt.err)

			if recorder.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}
			if got := recorder.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}

			var response apperrors.Response
			if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if response.Message != tt.wantMsg {
				t.Errorf("message = %q, want %q", response.Message, tt.wantMsg)
			}
		})
	}
}
