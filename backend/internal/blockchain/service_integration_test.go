//go:build integration

package blockchain

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func localNodeService(t *testing.T) (*Service, string) {
	t.Helper()
	endpoint := os.Getenv("NANO_RPC_URL")
	if endpoint == "" {
		endpoint = "http://[::1]:45000"
	}

	service, err := NewService(endpoint)
	if err != nil {
		t.Fatalf("create blockchain service for %q: %v", endpoint, err)
	}
	t.Cleanup(func() {
		if err := service.Close(); err != nil {
			t.Errorf("close blockchain service: %v", err)
		}
	})
	return service, endpoint
}

func TestLocalNodeHealthCheck(t *testing.T) {
	service, endpoint := localNodeService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := service.HealthCheck(ctx); err != nil {
		t.Fatalf("health check against local Nano node at %q failed: %v", endpoint, err)
	}

	t.Logf("blockchain service health check passed against %q", endpoint)
}

func TestLocalNodeReadOnlyClient(t *testing.T) {
	// The bundled dev network always has this public genesis account. Use
	// its open block rather than assuming the account has no later activity.
	const devGenesisAccount = "nano_3e3j5tkog48pnny9dmfzj1r16pg8t1e76dz5tmac6iq689wyjfpiij4txtdo"
	service, _ := localNodeService(t)
	client := service.Client()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	info, err := client.GetAccountInfo(ctx, devGenesisAccount, true)
	if err != nil {
		t.Fatalf("read dev genesis account from local dev node: %v", err)
	}
	if len(info.OpenBlock) != 64 || info.Balance == "" || ValidateAccountAddress(info.RepresentativeBlock) != nil {
		t.Fatalf("unexpected dev account info: %+v", info)
	}
	history, err := client.GetAccountHistory(ctx, devGenesisAccount, 1, info.OpenBlock)
	if err != nil || len(history.Entries) != 1 || !strings.EqualFold(history.Entries[0].Hash, info.OpenBlock) {
		t.Fatalf("history at open block %q = %+v (%v)", info.OpenBlock, history, err)
	}
	block, err := client.GetBlock(ctx, info.OpenBlock)
	if err != nil {
		t.Fatalf("read genesis block: %v", err)
	}
	// Older nodes may return the legacy xrb_ prefix for the same account.
	account := strings.Replace(block.Account, "xrb_", "nano_", 1)
	if block.Type != "open" || account != devGenesisAccount {
		t.Fatalf("genesis block type/account = %q/%q", block.Type, block.Account)
	}
}
