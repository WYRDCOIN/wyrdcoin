package tests

import (
	"fmt"
	"net/http/httptest"
	"testing"
)

// TestMain is the main entry point for running tests
// It sets up any test fixtures and runs cleanup after all tests complete
func TestMain(m *testing.M) {
	// Run all tests
	m.Run()
}

// Helper function to create test server responses
func createTestResponse(t *testing.T, status int, body interface{}) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	rec.WriteHeader(status)

	// Set body
	if body != nil {
		rec.Write([]byte(fmt.Sprintf("%v", body)))
	}

	return rec
}
