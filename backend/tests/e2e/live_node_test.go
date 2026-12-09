//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	devGenesisHash          = "BDDE75CBFB1D2ED9503F2D2C3F55C917357B4DB42139928AEEB4F71F32A54622"
	devGenesisBalance       = "340282366920938463463374607431768211455"
	devBalanceAfterTransfer = "340282366920938463463374607431768211415"
	sender                  = "wyrd_3is3ai76y7oiurtmsmrhkdj1994dumsqa4my4w6j3gkhy1mbhdri6s8haiaa"
	recipient               = "wyrd_3xkm8hx881xpnayyzoyy7dwcnjiwp35wshrktmpx79qmp9otew5d3trwtsbs"
	// Fork development-network fixture key, matching genesis_dev_keypair.json
	// and the dev_private_key_data/dev_public_key_data entries in
	// network_params.cpp (kept in sync by scripts/cmd/generate-genesis).
	// Never send this to an external RPC endpoint.
	devGenesisKey = "184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD6608"
)

func TestLiveDevNodeWalletJourney(t *testing.T) {
	binary := os.Getenv("WYRDCOIN_E2E_NODE_BINARY")
	if binary == "" {
		t.Skip("run make test-e2e-live to enable the dev-node test")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	host, port := freeLoopbackAddress(t)
	endpoint := "http://" + net.JoinHostPort(host, port)
	cmd := exec.CommandContext(t.Context(), binary,
		"--daemon", "--network", "dev", "--data_path", dir,
		"--config", "rpc.enable=true", "--config", "node.peering_port=0", "--config", "node.work_threads=1", "--config", "node.enable_upnp=false",
		"--rpcconfig", `address="::ffff:127.0.0.1"`, "--rpcconfig", "port="+port, "--rpcconfig", "enable_control=true",
		"--disable_reachout", "--disable_reachout_preconfigured", "--disable_tcp_realtime", "--disable_bootstrap_listener")
	cmd.Dir = dir
	exit := startProcess(t, cmd, "dev-node")
	transport := &http.Transport{} // Direct loopback only: never use environment proxies.
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Timeout: 8 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	awaitDevNetwork(t, exit, client, endpoint)
	// An isolated node needs a local dev representative to confirm blocks.
	var votingWallet struct{ Wallet string }
	if err := nodeRPC(t.Context(), client, endpoint, map[string]string{"action": "wallet_create"}, &votingWallet); err != nil {
		t.Fatal(err)
	}
	var voter struct{ Account string }
	if err := nodeRPC(t.Context(), client, endpoint, map[string]string{
		"action": "wallet_add", "wallet": votingWallet.Wallet, "key": devGenesisKey, "work": "false",
	}, &voter); err != nil || voter.Account != sender {
		t.Fatalf("configure dev voter: account %q, error %v", voter.Account, err)
	}

	runWalletJourney(t, endpoint, func(block map[string]string, root, threshold string) (string, string, string) {
		if threshold != "ffc0000000000000" {
			t.Fatalf("unexpected dev transfer work threshold %q", threshold)
		}
		// Run the same generator used in the browser worker. Only public
		// work parameters are passed to it.
		output, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", `
			import {generateTransferWork} from '../../../frontend/public/transfer-work.mjs';
			console.log(generateTransferWork(process.argv[1], process.argv[2]));
		`, root, threshold).CombinedOutput()
		if err != nil {
			t.Fatalf("generate frontend work: %v\n%s", err, output)
		}
		work := strings.TrimSpace(string(output))
		// Recheck the same endpoint just before asking the test-owned node
		// to sign. block_create with supplied work does not publish a block.
		if err := requireDevNetwork(t.Context(), client, endpoint); err != nil {
			t.Fatal(err)
		}
		var signed struct {
			Hash  string
			Block struct{ Signature, Work string }
		}
		err = nodeRPC(t.Context(), client, endpoint, map[string]string{
			"action": "block_create", "json_block": "true", "type": "state", "key": devGenesisKey,
			"previous": block["previous"], "representative": block["representative"], "balance": block["balance"],
			"link": block["link_as_account"], "work": work,
		}, &signed)
		if err != nil {
			t.Fatalf("sign dev transfer with frontend work: %v", err)
		}
		if len(signed.Block.Signature) != 128 || len(signed.Block.Work) != 16 || len(signed.Hash) != 64 {
			t.Fatal("node did not return a signed block with work and hash")
		}
		return signed.Block.Signature, work, signed.Hash
	})
}

// Publish a claim directly on the test-owned node to check the read-side
// accounting without implementing a wallet claim API in this step.
func claimDevTransfer(t *testing.T, endpoint, source string) string {
	t.Helper()
	client := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	if err := requireDevNetwork(t.Context(), client, endpoint); err != nil {
		t.Fatal(err)
	}
	const fixtureKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	var signed struct{ Hash, Block string }
	if err := nodeRPC(t.Context(), client, endpoint, map[string]string{
		"action": "block_create", "type": "state", "key": fixtureKey,
		"previous": strings.Repeat("0", 64), "representative": sender, "balance": "40",
		"link": source, "difficulty": "ffc0000000000000",
	}, &signed); err != nil {
		t.Fatalf("create dev claim: %v", err)
	}
	var published struct{ Hash string }
	if err := nodeRPC(t.Context(), client, endpoint, map[string]string{
		"action": "process", "subtype": "receive", "block": signed.Block,
	}, &published); err != nil || published.Hash == "" || published.Hash != signed.Hash {
		t.Fatalf("publish dev claim: hash %q, error %v", published.Hash, err)
	}
	return published.Hash
}

func awaitDevNetwork(t *testing.T, exit <-chan error, client *http.Client, endpoint string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-exit:
			t.Fatalf("dev node exited during startup: %v", err)
		case <-ctx.Done():
			t.Fatalf("dev RPC did not become available: %v", ctx.Err())
		case <-ticker.C:
			err := requireDevNetwork(ctx, client, endpoint)
			if err == nil {
				return
			}
			// Retry connection failures while the RPC listener starts up. An
			// unexpected RPC response or network identity is a hard failure.
			var transportErr *url.Error
			if !errors.As(err, &transportErr) {
				t.Fatal(err)
			}
		}
	}
}

func requireDevNetwork(ctx context.Context, client *http.Client, endpoint string) error {
	var version struct {
		Network string `json:"network"`
		Genesis string `json:"network_identifier"`
	}
	if err := nodeRPC(ctx, client, endpoint, map[string]string{"action": "version"}, &version); err != nil {
		return fmt.Errorf("check dev node network: %w", err)
	}
	if version.Network != "dev" || !strings.EqualFold(version.Genesis, devGenesisHash) {
		return fmt.Errorf("refusing to use RPC endpoint %s: got network %q and genesis %q, want bundled dev network", endpoint, version.Network, version.Genesis)
	}
	return nil
}

func TestDevNetworkGuard(t *testing.T) {
	for _, tc := range []struct {
		name, network, genesis string
		allowed                bool
	}{
		{name: "bundled dev network", network: "dev", genesis: devGenesisHash, allowed: true},
		{name: "production", network: "live", genesis: "production genesis"},
		{name: "wrong network with dev genesis", network: "live", genesis: devGenesisHash},
		{name: "dev with wrong genesis", network: "dev", genesis: "other genesis"},
		{name: "missing genesis", network: "dev"},
		{name: "missing network", genesis: devGenesisHash},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]string
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || r.Method != http.MethodPost || request["action"] != "version" {
					t.Errorf("guard did not use the read-only version RPC: %v (%v)", request, err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				writeJSON(w, map[string]string{"network": tc.network, "network_identifier": tc.genesis})
			}))
			t.Cleanup(server.Close)
			if err := requireDevNetwork(t.Context(), server.Client(), server.URL); (err == nil) != tc.allowed {
				t.Fatalf("network guard error = %v, want allowed=%v", err, tc.allowed)
			}
		})
	}
}

func nodeRPC(ctx context.Context, client *http.Client, endpoint string, payload map[string]string, out any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("RPC HTTP status %s", resp.Status)
	}
	response, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return err
	}
	var rpcError struct{ Error string }
	if err := json.Unmarshal(response, &rpcError); err != nil {
		return err
	}
	if rpcError.Error != "" {
		return fmt.Errorf("RPC error: %s", rpcError.Error)
	}
	return json.Unmarshal(response, out)
}
