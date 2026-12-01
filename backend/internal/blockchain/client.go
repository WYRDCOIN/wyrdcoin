// Package blockchain contains Nano blockchain integration.
package blockchain

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultRPCTimeout = 10 * time.Second

// Client sends requests to a Nano node's RPC endpoint.
type Client struct {
	endpoint   string
	httpClient *http.Client
}

// NewClient constructs a Nano RPC client using a default HTTP timeout.
func NewClient(endpoint string) (*Client, error) {
	return NewClientWithHTTPClient(endpoint, &http.Client{Timeout: defaultRPCTimeout})
}

// NewClientWithHTTPClient constructs a Nano RPC client with a caller-provided
// HTTP client. This allows applications to customize transport behavior and
// tests to inject a local or in-memory transport.
func NewClientWithHTTPClient(endpoint string, httpClient *http.Client) (*Client, error) {
	endpoint = strings.TrimSpace(endpoint)
	parsed, err := url.ParseRequestURI(endpoint)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("invalid Nano RPC endpoint %q: must be an absolute HTTP or HTTPS URL", endpoint)
	}
	if httpClient == nil {
		return nil, fmt.Errorf("Nano RPC HTTP client cannot be nil")
	}

	return &Client{
		endpoint:   strings.TrimRight(endpoint, "/"),
		httpClient: httpClient,
	}, nil
}

// Endpoint returns the configured Nano RPC endpoint.
func (c *Client) Endpoint() string {
	if c == nil {
		return ""
	}
	return c.endpoint
}

// HTTPClient returns the HTTP client used for RPC requests.
func (c *Client) HTTPClient() *http.Client {
	if c == nil {
		return nil
	}
	return c.httpClient
}
