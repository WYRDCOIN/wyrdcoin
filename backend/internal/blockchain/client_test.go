package blockchain

import (
	"net/http"
	"testing"
	"time"
)

func TestNewClient(t *testing.T) {
	client, err := NewClient("http://localhost:7076/")
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if got, want := client.Endpoint(), "http://localhost:7076"; got != want {
		t.Errorf("Endpoint() = %q, want %q", got, want)
	}
	if got, want := client.HTTPClient().Timeout, defaultRPCTimeout; got != want {
		t.Errorf("HTTPClient().Timeout = %s, want %s", got, want)
	}
}

func TestNewClientWithHTTPClient(t *testing.T) {
	httpClient := &http.Client{Timeout: 3 * time.Second}
	client, err := NewClientWithHTTPClient("https://nano.example/rpc", httpClient)
	if err != nil {
		t.Fatalf("NewClientWithHTTPClient() error = %v", err)
	}
	if client.HTTPClient() != httpClient {
		t.Error("NewClientWithHTTPClient() did not retain provided HTTP client")
	}
}

func TestNewClientRejectsInvalidInputs(t *testing.T) {
	tests := []struct {
		name       string
		endpoint   string
		httpClient *http.Client
	}{
		{name: "empty endpoint", endpoint: "", httpClient: http.DefaultClient},
		{name: "relative endpoint", endpoint: "/rpc", httpClient: http.DefaultClient},
		{name: "unsupported scheme", endpoint: "ftp://nano.example/rpc", httpClient: http.DefaultClient},
		{name: "missing host", endpoint: "http:///rpc", httpClient: http.DefaultClient},
		{name: "nil HTTP client", endpoint: "http://localhost:7076", httpClient: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if client, err := NewClientWithHTTPClient(tt.endpoint, tt.httpClient); err == nil {
				t.Errorf("NewClientWithHTTPClient() = %#v, want error", client)
			}
		})
	}
}
