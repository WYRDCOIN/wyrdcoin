package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// RequestBuilder helps construct test HTTP requests
type RequestBuilder struct {
	method  string
	url     string
	headers map[string]string
	body    interface{}
}

// NewRequestBuilder creates a new request builder
func NewRequestBuilder() *RequestBuilder {
	return &RequestBuilder{
		method: http.MethodGet,
		headers: make(map[string]string),
	}
}

// WithMethod sets the HTTP method
func (b *RequestBuilder) WithMethod(method string) *RequestBuilder {
	b.method = method
	return b
}

// WithURL sets the URL path
func (b *RequestBuilder) WithURL(url string) *RequestBuilder {
	b.url = url
	return b
}

// WithHeader adds a header
func (b *RequestBuilder) WithHeader(key, value string) *RequestBuilder {
	b.headers[key] = value
	return b
}

// WithBody sets the request body
func (b *RequestBuilder) WithBody(body interface{}) *RequestBuilder {
	b.body = body
	return b
}

// Build creates a test HTTP request
func (b *RequestBuilder) Build() *http.Request {
	var bodyReader *bytes.Reader

	if b.body != nil {
		bodyBytes, _ := json.Marshal(b.body)
		bodyReader = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequest(b.method, b.url, bodyReader)
	if err != nil {
		panic(fmt.Sprintf("failed to create request: %v", err))
	}

	for key, value := range b.headers {
		req.Header.Set(key, value)
	}

	return req
}

// TestResponseValidator helps validate test responses
type TestResponseValidator struct {
	recorder *httptest.ResponseRecorder
	t        *testing.T
}

// NewValidator creates a new response validator
func NewValidator(t *testing.T, rec *httptest.ResponseRecorder) *TestResponseValidator {
	return &TestResponseValidator{
		recorder: rec,
		t:        t,
	}
}

// StatusCode validates the response status code
func (v *TestResponseValidator) StatusCode(expected int) *TestResponseValidator {
	if v.recorder.Code != expected {
		v.t.Errorf("Expected status code %d, got %d", expected, v.recorder.Code)
	}
	return v
}

// Body validates the response body
func (v *TestResponseValidator) Body(expected interface{}) *TestResponseValidator {
	expectedJSON, _ := json.Marshal(expected)

	if !bytes.Equal(v.recorder.Body.Bytes(), expectedJSON) {
		v.t.Errorf("Expected body: %s, got: %s", expectedJSON, v.recorder.Body.String())
	}
	return v
}

// Header validates a response header
func (v *TestResponseValidator) Header(key, expected string) *TestResponseValidator {
	actual := v.recorder.Header().Get(key)
	if actual != expected {
		v.t.Errorf("Expected header %s: %s, got: %s", key, expected, actual)
	}
	return v
}

// Success validates a successful response
func (v *TestResponseValidator) Success() *TestResponseValidator {
	return v.StatusCode(http.StatusOK).Body(map[string]interface{}{"success": true})
}

// Error validates an error response
func (v *TestResponseValidator) Error(code int, message string) *TestResponseValidator {
	return v.StatusCode(code).Body(map[string]interface{}{"error": message, "code": code})
}

// WithTimeout sets a timeout for the test
func WithTimeout(d time.Duration) func(t *testing.T) {
	return func(t *testing.T) {
		t.Setenv("TEST_TIMEOUT", d.String())
	}
}

// CreateTestResponse creates a test HTTP response
func CreateTestResponse(t *testing.T, status int, body interface{}) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	rec.WriteHeader(status)

	if body != nil {
		bodyBytes, _ := json.Marshal(body)
		rec.Write(bodyBytes)
	}

	return rec
}

// AssertEqual asserts two values are equal
func AssertEqual(t *testing.T, expected, actual interface{}, msg string) {
	t.Helper()
	if fmt.Sprintf("%v", expected) != fmt.Sprintf("%v", actual) {
		t.Errorf("%s: expected %v, got %v", msg, expected, actual)
	}
}

// AssertNil asserts a value is nil
func AssertNil(t *testing.T, value interface{}, msg string) {
	t.Helper()
	if value != nil {
		t.Errorf("%s: expected nil, got %v", msg, value)
	}
}

// AssertNotNil asserts a value is not nil
func AssertNotNil(t *testing.T, value interface{}, msg string) {
	t.Helper()
	if value == nil {
		t.Errorf("%s: expected non-nil, got nil", msg)
	}
}

// AssertContains asserts a string contains a substring
func AssertContains(t *testing.T, s, substr string, msg string) {
	t.Helper()
	if !bytes.Contains([]byte(s), []byte(substr)) {
		t.Errorf("%s: expected substring %s not found in %s", msg, substr, s)
	}
}
