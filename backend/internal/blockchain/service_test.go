//go:build !integration

package blockchain

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestNewService(t *testing.T) {
	service, err := NewService("http://localhost:7076")
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	if service.Client() == nil || service.Client().Endpoint() != "http://localhost:7076" {
		t.Errorf("Client() = %#v, want configured Nano client", service.Client())
	}
	if err := service.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestNewServiceRejectsInvalidClientAndEndpoint(t *testing.T) {
	if service, err := NewService("invalid"); err == nil {
		_ = service.Close()
		t.Fatal("NewService(invalid endpoint) error = nil, want error")
	}
	if service, err := NewServiceWithClient(nil); err == nil {
		_ = service.Close()
		t.Fatal("NewServiceWithClient(nil) error = nil, want error")
	}
	if service, err := NewServiceWithClient(&Client{}); err == nil {
		_ = service.Close()
		t.Fatal("NewServiceWithClient(uninitialized client) error = nil, want error")
	}
}

func TestBlockchainServiceHealthCheck(t *testing.T) {
	t.Run("healthy node", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, r *http.Request) {
			assertRPCRequest(t, r, map[string]string{"action": "version"})
			w.Write([]byte(`{"node_vendor":"Nano","rpc_version":"2"}`))
		})
		service, err := NewServiceWithClient(client)
		if err != nil {
			t.Fatalf("NewServiceWithClient() error = %v", err)
		}
		if err := service.HealthCheck(context.Background()); err != nil {
			t.Fatalf("HealthCheck() error = %v", err)
		}
	})

	t.Run("RPC error", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(`{"error":"node unavailable"}`))
		})
		service, err := NewServiceWithClient(client)
		if err != nil {
			t.Fatalf("NewServiceWithClient() error = %v", err)
		}
		if err := service.HealthCheck(context.Background()); err == nil {
			t.Fatal("HealthCheck() error = nil, want RPC error")
		}
	})

	t.Run("invalid version response", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
		service, err := NewServiceWithClient(client)
		if err != nil {
			t.Fatalf("NewServiceWithClient() error = %v", err)
		}
		if err := service.HealthCheck(context.Background()); err == nil {
			t.Fatal("HealthCheck() error = nil, want invalid response error")
		}
	})

	t.Run("timeout", func(t *testing.T) {
		client := newRPCFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(10 * time.Millisecond)
			w.Write([]byte(`{"rpc_version":"2"}`))
		})
		service, err := NewServiceWithClient(client)
		if err != nil {
			t.Fatalf("NewServiceWithClient() error = %v", err)
		}
		service.healthCheckTimeout = time.Nanosecond
		if err := service.HealthCheck(context.Background()); err == nil {
			t.Fatal("HealthCheck() error = nil, want timeout error")
		}
	})
}

func TestNilBlockchainService(t *testing.T) {
	var service *Service
	if service.Client() != nil {
		t.Error("nil service Client() should return nil")
	}
	if err := service.HealthCheck(context.Background()); err == nil {
		t.Error("nil service HealthCheck() error = nil, want error")
	}
	if err := service.Close(); err != nil {
		t.Errorf("nil service Close() error = %v, want nil", err)
	}
}
