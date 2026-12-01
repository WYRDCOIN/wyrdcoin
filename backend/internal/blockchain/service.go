// Package blockchain contains Nano blockchain integration.
package blockchain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const defaultHealthCheckTimeout = 5 * time.Second

// Service coordinates access to a Nano RPC client and applies bounded
// timeouts to network health checks.
type Service struct {
	client             *Client
	healthCheckTimeout time.Duration
}

// NewService creates a blockchain service with a client configured to use the
// supplied Nano RPC endpoint and the default health-check timeout.
func NewService(endpoint string) (*Service, error) {
	client, err := NewClient(endpoint)
	if err != nil {
		return nil, fmt.Errorf("initialize blockchain service: %w", err)
	}
	return NewServiceWithClient(client)
}

// NewServiceWithClient creates a blockchain service around an existing client.
// The service does not take ownership of or close the client's HTTP transport.
func NewServiceWithClient(client *Client) (*Service, error) {
	if client == nil || client.HTTPClient() == nil || strings.TrimSpace(client.Endpoint()) == "" {
		return nil, errors.New("Nano RPC client is required")
	}
	return &Service{client: client, healthCheckTimeout: defaultHealthCheckTimeout}, nil
}

// Client returns the RPC client used by the service.
func (s *Service) Client() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

// HealthCheck verifies that the Nano RPC endpoint is reachable and returning a
// valid response by querying node_version.
func (s *Service) HealthCheck(ctx context.Context) error {
	if s == nil || s.client == nil {
		return errors.New("blockchain service is not initialized")
	}
	timeout := s.healthCheckTimeout
	if timeout <= 0 {
		return fmt.Errorf("blockchain health-check timeout must be positive, got %s", timeout)
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var response struct {
		NodeVendor   string `json:"node_vendor"`
		StoreVersion string `json:"store_version"`
		RPCVersion   string `json:"rpc_version"`
	}
	if err := s.client.call(checkCtx, map[string]string{"action": "version"}, &response); err != nil {
		return fmt.Errorf("blockchain health check: %w", err)
	}
	if response.NodeVendor == "" && response.RPCVersion == "" && response.StoreVersion == "" {
		return errors.New("blockchain health check: Nano RPC version response is missing version fields")
	}
	return nil
}

// Close releases idle HTTP connections owned by the service's client. It is
// safe to call repeatedly and does not prevent future requests.
func (s *Service) Close() error {
	if s == nil || s.client == nil || s.client.HTTPClient() == nil {
		return nil
	}
	transport, ok := s.client.HTTPClient().Transport.(*http.Transport)
	if ok {
		transport.CloseIdleConnections()
	} else {
		s.client.HTTPClient().CloseIdleConnections()
	}
	return nil
}
