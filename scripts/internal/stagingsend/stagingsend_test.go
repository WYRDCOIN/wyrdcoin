package stagingsend

import (
	"bytes"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wyrdcoin/scripts/internal/devsend"
)

const (
	testDevKey = "184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD6608"
	// The target's public key as the node would report it via account_key.
	testTargetKey = "A1B2C3D4E5F60718293A4B5C6D7E8F90A1B2C3D4E5F60718293A4B5C6D7E8F90"
	testFrontier  = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	testBlockHash = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
)

var (
	// A harmless deterministic test seed, unrelated to either network key.
	testOtherKey = strings.Repeat("0", 64)
	// A format-valid account ID distinct from the genesis account.
	testTarget = "wyrd_1" + strings.Repeat("1", 59)
	testRep    = "wyrd_1" + strings.Repeat("3", 59)
)

// fakeClient answers the RPC actions the send flow uses and records every
// action it receives.
type fakeClient struct {
	responses      map[string]map[string]any
	calls          []string
	blockKeys      []string
	genesisAccount string
}

func newFakeClient(balance string) *fakeClient {
	return newFakeClientForNetwork(balance, "dev", GenesisHash, devsend.GenesisAccount)
}

func newFakeClientForNetwork(balance, network, genesisHash, genesisAccount string) *fakeClient {
	return &fakeClient{genesisAccount: genesisAccount, responses: map[string]map[string]any{
		"version": {
			"network":            network,
			"network_identifier": genesisHash,
		},
		"validate_account_number": {"valid": "1"},
		"account_info": {
			"frontier":       testFrontier,
			"representative": testRep,
			"balance":        balance,
		},
		"account_key": {"key": testTargetKey},
	}, calls: nil}
}

func (c *fakeClient) RPC(action string, fields map[string]any) (map[string]any, error) {
	c.calls = append(c.calls, action)
	if action == "block_create" {
		key, _ := fields["key"].(string)
		c.blockKeys = append(c.blockKeys, key)
	}
	if response, ok := c.responses[action]; ok {
		return response, nil
	}
	if action == "block_create" {
		balance, _ := fields["balance"].(string)
		return map[string]any{
			"hash": testBlockHash,
			"block": map[string]any{
				"account":         c.genesisAccount,
				"previous":        testFrontier,
				"representative":  testRep,
				"balance":         balance,
				"type":            "state",
				"link":            testTargetKey,
				"link_as_account": fields["link"],
			},
		}, nil
	}
	if action == "process" {
		return map[string]any{"hash": testBlockHash}, nil
	}
	return nil, fmt.Errorf("fake client has no response for %s", action)
}

func (c *fakeClient) saw(action string) bool {
	for _, name := range c.calls {
		if name == action {
			return true
		}
	}
	return false
}

func oneWYRD() *big.Int {
	amount, err := devsend.WyrdAmount("1")
	if err != nil {
		panic(err)
	}
	return amount
}

func TestNetworkIdentityBeta(t *testing.T) {
	identity, err := networkIdentity("beta")
	if err != nil {
		t.Fatal(err)
	}
	if identity.name != "beta" || identity.hash != "5812D4BE635A93787B5EFCF02076B7F838A2FE52E803208AE212A1D0CE3545FF" ||
		identity.account != "wyrd_377dnsahyabt9k1jqc4pkdm5w6yy4fhx833qdhnaxhx1y6t7k98afuymtsd9" || identity.port != BetaDefaultRPCPort {
		t.Errorf("networkIdentity(beta) = %+v", identity)
	}
}

func TestAccountFromPrivateKey(t *testing.T) {
	account, err := AccountFromPrivateKey(testDevKey)
	if err != nil {
		t.Fatalf("AccountFromPrivateKey(dev) returned error: %v", err)
	}
	if account != devsend.GenesisAccount {
		t.Errorf("AccountFromPrivateKey(dev) = %s, want %s", account, devsend.GenesisAccount)
	}
	account, err = AccountFromPrivateKey(testOtherKey)
	if err != nil || account == "" {
		t.Fatalf("AccountFromPrivateKey(test seed) = %q, %v", account, err)
	}
	// Lowercase hex is accepted as well.
	if account, err := AccountFromPrivateKey(strings.ToLower(testDevKey)); err != nil || account != devsend.GenesisAccount {
		t.Errorf("AccountFromPrivateKey(lowercase) = %s, %v", account, err)
	}
}

func TestAccountFromPrivateKeyRejectsInvalidKeys(t *testing.T) {
	for _, key := range []string{"", "00", strings.Repeat("g", 64), strings.Repeat("0", 63), testDevKey + "00"} {
		_, err := AccountFromPrivateKey(key)
		if err == nil {
			t.Errorf("AccountFromPrivateKey accepted an invalid key")
			continue
		}
		if key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("AccountFromPrivateKey leaked the key in its error: %v", err)
		}
	}
}

func TestParseRPCURL(t *testing.T) {
	host, port, err := ParseRPCURL("http://127.0.0.1:24500")
	if err != nil || host != "127.0.0.1" || port != 24500 {
		t.Errorf("ParseRPCURL(default) = %s, %d, %v", host, port, err)
	}
	host, port, err = ParseRPCURL("http://[::1]")
	if err != nil || host != "::1" || port != DefaultRPCPort {
		t.Errorf("ParseRPCURL(::1) = %s, %d, %v", host, port, err)
	}
	if _, _, err := ParseRPCURL("http://localhost:1234"); err != nil {
		t.Errorf("ParseRPCURL(localhost) returned error: %v", err)
	}
	host, port, err = ParseNetworkRPCURL("http://127.0.0.1", "beta")
	if err != nil || host != "127.0.0.1" || port != BetaDefaultRPCPort {
		t.Errorf("ParseNetworkRPCURL(beta) = %s, %d, %v", host, port, err)
	}
	for _, raw := range []string{
		"https://127.0.0.1:24500",
		"http://10.0.0.5:24500",
		"http://nas.example.invalid:24500",
		"http://127.0.0.1:24500/admin",
		"http://127.0.0.1:24500/?x=1",
		"http://user@127.0.0.1:24500",
		"http://127.0.0.1:0",
		"http://127.0.0.1:99999",
		"ftp://127.0.0.1:24500",
		"not a url",
	} {
		if _, _, err := ParseRPCURL(raw); err == nil {
			t.Errorf("ParseRPCURL(%q) accepted an unsafe endpoint", raw)
		}
	}
}

func TestLoadBetaPrivateKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "genesis_beta_keypair.json")
	content := `{"private_key":"` + testOtherKey + `","account":"` + BetaGenesisAccount + `"}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := LoadBetaPrivateKey(path)
	if err != nil || key != testOtherKey {
		t.Fatalf("LoadBetaPrivateKey() = %q, %v", key, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBetaPrivateKey(path); err == nil {
		t.Fatal("LoadBetaPrivateKey accepted a group-readable keypair")
	}
}

func TestLoadPrivateKeyFromEnv(t *testing.T) {
	env := func(name string) string {
		if name == KeyEnvVar {
			return "  " + testDevKey + "\n"
		}
		return ""
	}
	key, err := LoadPrivateKey(env, "")
	if err != nil || key != testDevKey {
		t.Errorf("LoadPrivateKey(env) = %q, %v", key, err)
	}
	if _, err := LoadPrivateKey(func(string) string { return "" }, ""); err == nil {
		t.Errorf("LoadPrivateKey accepted a missing key")
	}
}

func TestLoadPrivateKeyFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "genesis.key")
	if err := os.WriteFile(path, []byte(testDevKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := LoadPrivateKey(func(string) string { return "" }, path)
	if err != nil || key != testDevKey {
		t.Errorf("LoadPrivateKey(file) = %q, %v", key, err)
	}
	// A key file readable by other users is refused.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(testDevKey), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPrivateKey(func(string) string { return "" }, path); err == nil {
		t.Errorf("LoadPrivateKey accepted a world-readable key file")
	}
	// A directory is not a key file.
	if _, err := LoadPrivateKey(func(string) string { return "" }, dir); err == nil {
		t.Errorf("LoadPrivateKey accepted a directory as a key file")
	}
	// An empty key file is refused.
	empty := filepath.Join(dir, "empty.key")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPrivateKey(func(string) string { return "" }, empty); err == nil {
		t.Errorf("LoadPrivateKey accepted an empty key file")
	}
}

func TestSendHappyPath(t *testing.T) {
	client := newFakeClient("340282366920938463463374607431768211455")
	var stdout bytes.Buffer
	hash, err := Send(client, Request{
		RPCURL:     "http://127.0.0.1:24500",
		Target:     testTarget,
		Amount:     oneWYRD(),
		AmountText: "1",
		Key:        testDevKey,
		AssumeYes:  true,
	}, strings.NewReader(""), &stdout)
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if hash != testBlockHash {
		t.Errorf("Send returned hash %s, want %s", hash, testBlockHash)
	}
	for _, action := range []string{"version", "validate_account_number", "account_info", "block_create", "account_key", "process"} {
		if !client.saw(action) {
			t.Errorf("Send did not call %s", action)
		}
	}
	if len(client.blockKeys) != 1 || client.blockKeys[0] != testDevKey {
		t.Errorf("block_create used key(s) %v", client.blockKeys)
	}
}

func TestSendBetaHappyPath(t *testing.T) {
	account, err := AccountFromPrivateKey(testOtherKey)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := networkIdentity("beta")
	if err != nil {
		t.Fatal(err)
	}
	identity.account = account
	client := newFakeClientForNetwork("100000000000000000000000000000000000000", "beta", BetaGenesisHash, account)
	var stdout bytes.Buffer
	hash, err := sendWithIdentity(client, Request{
		Network:    "beta",
		RPCURL:     "http://127.0.0.1:55000",
		Target:     testTarget,
		Amount:     oneWYRD(),
		AmountText: "1",
		Key:        testOtherKey,
		AssumeYes:  true,
	}, identity, strings.NewReader(""), &stdout)
	if err != nil {
		t.Fatalf("Send(beta) returned error: %v", err)
	}
	if hash != testBlockHash {
		t.Errorf("Send(beta) returned hash %s, want %s", hash, testBlockHash)
	}
	if len(client.blockKeys) != 1 || client.blockKeys[0] != testOtherKey {
		t.Errorf("beta block_create used key(s) %v", client.blockKeys)
	}
}

func TestSendConfirmation(t *testing.T) {
	// Wrong confirmation aborts before any block is created.
	client := newFakeClient("340282366920938463463374607431768211455")
	var stdout bytes.Buffer
	req := Request{
		RPCURL:     "http://127.0.0.1:24500",
		Target:     testTarget,
		Amount:     oneWYRD(),
		AmountText: "1",
		Key:        testDevKey,
	}
	_, err := Send(client, req, strings.NewReader("nope\n"), &stdout)
	if err == nil {
		t.Fatal("Send accepted a wrong confirmation")
	}
	if client.saw("block_create") {
		t.Error("Send created a block without confirmation")
	}
	// The prompt must show the recipient, amount, and network identity.
	for _, want := range []string{testTarget, GenesisHash, "dev"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("confirmation prompt is missing %q:\n%s", want, stdout.String())
		}
	}
	// The correct word confirms the send.
	client = newFakeClient("340282366920938463463374607431768211455")
	stdout.Reset()
	if _, err := Send(client, req, strings.NewReader("send\n"), &stdout); err != nil {
		t.Fatalf("Send with confirmation aborted: %v", err)
	}
	if !client.saw("process") {
		t.Error("Send did not submit the confirmed block")
	}
}

func TestSendRefusesWrongNetwork(t *testing.T) {
	for _, network := range []string{"live", "beta", ""} {
		client := newFakeClient("340282366920938463463374607431768211455")
		client.responses["version"] = map[string]any{"network": network, "network_identifier": GenesisHash}
		_, err := Send(client, Request{Target: testTarget, Amount: oneWYRD(), Key: testDevKey, AssumeYes: true}, strings.NewReader(""), &bytes.Buffer{})
		if err == nil {
			t.Errorf("Send accepted network %q", network)
			continue
		}
		if client.saw("block_create") {
			t.Errorf("Send created a block on network %q", network)
		}
	}
	// A dev-named node with a different genesis hash is also refused.
	client := newFakeClient("340282366920938463463374607431768211455")
	client.responses["version"] = map[string]any{"network": "dev", "network_identifier": strings.Repeat("0", 64)}
	_, err := Send(client, Request{Target: testTarget, Amount: oneWYRD(), Key: testDevKey, AssumeYes: true}, strings.NewReader(""), &bytes.Buffer{})
	if err == nil {
		t.Fatal("Send accepted an unexpected network identifier")
	}
	if client.saw("block_create") {
		t.Error("Send created a block on the wrong network")
	}
}

func TestSendBetaRefusesWrongGenesisHash(t *testing.T) {
	client := newFakeClientForNetwork("100000000000000000000000000000000000000", "beta", GenesisHash, BetaGenesisAccount)
	_, err := Send(client, Request{Network: "beta", Target: testTarget, Amount: oneWYRD(), Key: testOtherKey, AssumeYes: true}, strings.NewReader(""), &bytes.Buffer{})
	if err == nil {
		t.Fatal("Send accepted beta with a non-beta genesis hash")
	}
	if client.saw("block_create") {
		t.Error("Send created a block on beta with the wrong genesis hash")
	}
}

func TestSendRefusesWrongKeyAccount(t *testing.T) {
	client := newFakeClient("340282366920938463463374607431768211455")
	_, err := Send(client, Request{Target: testTarget, Amount: oneWYRD(), Key: testOtherKey, AssumeYes: true}, strings.NewReader(""), &bytes.Buffer{})
	if err == nil {
		t.Fatal("Send accepted a key that does not control the genesis account")
	}
	if strings.Contains(err.Error(), testOtherKey) {
		t.Errorf("Send leaked the key in its error: %v", err)
	}
	if client.saw("block_create") {
		t.Error("Send created a block with the wrong key")
	}
}

func TestSendRejectsInvalidInputBeforeRPC(t *testing.T) {
	client := newFakeClient("340282366920938463463374607431768211455")
	cases := []Request{
		{Target: "not-an-account", Amount: oneWYRD(), Key: testDevKey},
		{Target: testTarget, Amount: big.NewInt(0), Key: testDevKey},
		{Target: testTarget, Amount: oneWYRD(), Key: "00"},
	}
	for i, req := range cases {
		_, err := Send(client, req, strings.NewReader(""), &bytes.Buffer{})
		if err == nil {
			t.Errorf("Send case %d accepted invalid input", i)
		}
	}
	if len(client.calls) != 0 {
		t.Errorf("Send made RPC calls with invalid input: %v", client.calls)
	}
}

func TestSendRefusesInsufficientBalance(t *testing.T) {
	client := newFakeClient("5")
	_, err := Send(client, Request{Target: testTarget, Amount: oneWYRD(), Key: testDevKey, AssumeYes: true}, strings.NewReader(""), &bytes.Buffer{})
	if err == nil {
		t.Fatal("Send accepted an amount above the balance")
	}
	if client.saw("block_create") {
		t.Error("Send created a block without funds")
	}
}

func TestSendNeverPrintsTheKey(t *testing.T) {
	client := newFakeClient("340282366920938463463374607431768211455")
	var stdout bytes.Buffer
	_, err := Send(client, Request{Target: testTarget, Amount: oneWYRD(), Key: testDevKey, AssumeYes: true}, strings.NewReader(""), &stdout)
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if strings.Contains(stdout.String(), testDevKey) {
		t.Errorf("Send leaked the private key:\n%s", stdout.String())
	}
}
