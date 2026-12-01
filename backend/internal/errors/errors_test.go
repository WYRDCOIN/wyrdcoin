package errors

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestErrorWrappingPreservesCauseAndStatus(t *testing.T) {
	cause := stderrors.New("database is unavailable")
	err := Wrap("temporarily unavailable", http.StatusServiceUnavailable, cause)

	if got := err.Error(); got != "temporarily unavailable" {
		t.Fatalf("Error() = %q, want %q", got, "temporarily unavailable")
	}
	if !stderrors.Is(err, cause) {
		t.Fatal("wrapped error should preserve its cause")
	}
	if got := HTTPStatus(stderrors.Join(stderrors.New("context"), err)); got != http.StatusServiceUnavailable {
		t.Errorf("HTTPStatus() = %d, want %d", got, http.StatusServiceUnavailable)
	}
}

func TestWriteHTTP(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "application error",
			err:        Wrap("user not found", http.StatusNotFound, stderrors.New("private detail")),
			wantStatus: http.StatusNotFound,
			wantMsg:    "user not found",
		},
		{
			name:       "unknown error hides cause",
			err:        stderrors.New("database password leaked"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    "Internal Server Error",
		},
		{
			name:       "invalid status defaults to internal error",
			err:        New("bad status", http.StatusOK),
			wantStatus: http.StatusInternalServerError,

			wantMsg: "bad status",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			WriteHTTP(recorder, tt.err)

			if recorder.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}
			if got := recorder.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}

			var response Response
			if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if response.Message != tt.wantMsg {
				t.Errorf("response message = %q, want %q", response.Message, tt.wantMsg)
			}

			if tt.name == "unknown error hides cause" && response.Message == "database password leaked" {
				t.Error("unknown error details should not be disclosed")
			}
		})
	}
}
