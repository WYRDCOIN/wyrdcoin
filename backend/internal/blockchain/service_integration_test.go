//go:build integration

package blockchain

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLocalNodeHealthCheck(t *testing.T) {
	endpoint := os.Getenv("NANO_RPC_URL")
	if endpoint == "" {
		endpoint = "http://[::1]:45000"
	}

	service, err := NewService(endpoint)
	if err != nil {
		t.Fatalf("create blockchain service for %q: %v", endpoint, err)
	}
	defer func() {
		if err := service.Close(); err != nil {
			t.Errorf("close blockchain service: %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := service.HealthCheck(ctx); err != nil {
		t.Fatalf("health check against local Nano node at %q failed: %v", endpoint, err)
	}

	t.Logf("blockchain service health check passed against %q", endpoint)
}
