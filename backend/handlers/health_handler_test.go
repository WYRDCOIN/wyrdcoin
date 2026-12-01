package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthHandlerPropagatesCancellationWithoutLeakingErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check := func(checkCtx context.Context) error {
		if !errors.Is(checkCtx.Err(), context.Canceled) {
			t.Errorf("dependency context error = %v, want context.Canceled", checkCtx.Err())
		}
		return errors.New("private dependency error")
	}
	recorder := httptest.NewRecorder()
	NewHealthHandler(check, check).ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, "/health", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("health status = %d, want 503", recorder.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["status"] != "unavailable" || got["database"] != "unavailable" || got["node"] != "unavailable" {
		t.Errorf("health response = %v, want only public status fields", got)
	}
}
