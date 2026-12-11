// Package stagingsend transfers funds from the dev or beta genesis account to
// a target account. It is meant for operators bootstrapping private ledgers,
// reachable only over loopback RPC (normally through an SSH tunnel); it never
// accepts a private key on the command line and never prints one.
package stagingsend

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"filippo.io/edwards25519"
	"golang.org/x/crypto/blake2b"

	"github.com/wyrdcoin/scripts/internal/devsend"
)

// GenesisHash is the dev genesis block hash (RPC version.network_identifier).
// Beta has a separate hard-coded identity and genesis account below.
const GenesisHash = devsend.GenesisHash

const (
	BetaGenesisHash    = "5812D4BE635A93787B5EFCF02076B7F838A2FE52E803208AE212A1D0CE3545FF"
	BetaGenesisAccount = "wyrd_377dnsahyabt9k1jqc4pkdm5w6yy4fhx833qdhnaxhx1y6t7k98afuymtsd9"
)

// DefaultRPCPort is the dev staging node RPC port on the NAS host loopback.
// Beta uses its own port so the two deployments can never be confused.
const DefaultRPCPort = 24500
const BetaDefaultRPCPort = 55000

// KeyEnvVar is the environment variable holding the genesis private key when
// no --key-file is given.
const KeyEnvVar = "WYRD_GENESIS_PRIVATE_KEY"

const confirmationWord = "send"

// Request describes one bootstrap send. Amount must already be converted to
// exact raw units; AmountText is the original WYRD string, shown only to make
// the confirmation prompt readable.
type Request struct {
	Network    string
	RPCURL     string
	Target     string
	Amount     *big.Int
	AmountText string
	Key        string
	AssumeYes  bool
}

// ParseRPCURL parses a node RPC endpoint and refuses anything that is not
// plain HTTP on a loopback address. Private network RPC must never be published;
// connecting anywhere else means the operator is pointed at the wrong host.
func ParseRPCURL(raw string) (host string, port int, err error) {
	return parseRPCURL(raw, DefaultRPCPort)
}

// ParseNetworkRPCURL uses the default RPC port for the selected network while
// retaining ParseRPCURL's loopback-only restrictions.
func ParseNetworkRPCURL(raw, network string) (host string, port int, err error) {
	identity, identityErr := networkIdentity(network)
	if identityErr != nil {
		return "", 0, identityErr
	}
	return parseRPCURL(raw, identity.port)
}

func parseRPCURL(raw string, defaultPort int) (host string, port int, err error) {
	parsed, parseErr := url.Parse(raw)
	if parseErr != nil || parsed.User != nil || parsed.Path != "" && parsed.Path != "/" ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
		return "", 0, fmt.Errorf("RPC URL must be a plain http://loopback[:port] URL")
	}
	if !strings.EqualFold(parsed.Scheme, "http") {
		return "", 0, fmt.Errorf("RPC URL must use http (staging RPC is loopback-only)")
	}
	if parsed.Hostname() == "" {
		return "", 0, fmt.Errorf("RPC URL must include a host")
	}
	host = parsed.Hostname()
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		if !strings.EqualFold(host, "localhost") {
			return "", 0, fmt.Errorf("RPC URL host %q is not a loopback address; tunnel to the NAS instead of connecting directly", host)
		}
	}
	port = defaultPort
	if rawPort := parsed.Port(); rawPort != "" {
		value, convErr := strconv.Atoi(rawPort)
		if convErr != nil || value < 1 || value > 65535 {
			return "", 0, fmt.Errorf("RPC URL port must be between 1 and 65535")
		}
		port = value
	}
	return host, port, nil
}

// AccountFromPrivateKey derives the WYRD account controlled by a hex private
// key seed. This ledger's ed25519 uses BLAKE2b-512 instead of SHA-512, so the
// derivation is done locally rather than with the standard library. The key is
// never included in error messages.
func AccountFromPrivateKey(key string) (string, error) {
	seed, err := decodePrivateKey(key)
	if err != nil {
		return "", err
	}
	publicKey, pubErr := publicKeyFromSeed(seed)
	if pubErr != nil {
		return "", pubErr
	}
	return accountFromPublicKey(publicKey), nil
}

// LoadBetaPrivateKey reads the private_key field from a beta keypair JSON file
// that is readable only by its owner. It returns the key without printing it.
func LoadBetaPrivateKey(keypairFile string) (string, error) {
	info, err := os.Stat(keypairFile)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("beta keypair file %s is not a regular file", keypairFile)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return "", fmt.Errorf("beta keypair file %s is readable by other users; run chmod 600 %s", keypairFile, keypairFile)
	}
	data, err := os.ReadFile(keypairFile)
	if err != nil {
		return "", fmt.Errorf("cannot read beta keypair file %s", keypairFile)
	}
	var keypair struct {
		PrivateKey string `json:"private_key"`
	}
	if err := json.Unmarshal(data, &keypair); err != nil || strings.TrimSpace(keypair.PrivateKey) == "" {
		return "", fmt.Errorf("beta keypair file %s is invalid or missing private_key", keypairFile)
	}
	return strings.TrimSpace(keypair.PrivateKey), nil
}

// LoadPrivateKey reads the genesis private key from keyFile (a regular file
// the current user can read exclusively) or, when keyFile is empty, from the
// WYRD_GENESIS_PRIVATE_KEY environment variable. It returns the key without
// printing or logging it.
func LoadPrivateKey(env func(string) string, keyFile string) (string, error) {
	if keyFile == "" {
		key := strings.TrimSpace(env(KeyEnvVar))
		if key == "" {
			return "", fmt.Errorf("no genesis private key: set %s or pass --key-file", KeyEnvVar)
		}
		return key, nil
	}
	info, statErr := os.Stat(keyFile)
	if statErr != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("key file %s is not a regular file", keyFile)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return "", fmt.Errorf("key file %s is readable by other users; run chmod 600 %s", keyFile, keyFile)
	}
	data, readErr := os.ReadFile(keyFile)
	if readErr != nil {
		return "", fmt.Errorf("cannot read key file %s", keyFile)
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return "", fmt.Errorf("key file %s is empty", keyFile)
	}
	return key, nil
}

// Send performs the bootstrap transfer: it confirms the deployment identity,
// verifies the supplied key controls the genesis account, checks the balance,
// asks the operator to confirm (unless AssumeYes), and then performs the
// verified send. It returns the accepted block hash.
func Send(client devsend.Client, req Request, stdin io.Reader, stdout io.Writer) (string, error) {
	identity, err := networkIdentity(req.Network)
	if err != nil {
		return "", err
	}
	return sendWithIdentity(client, req, identity, stdin, stdout)
}

func sendWithIdentity(client devsend.Client, req Request, identity networkConfig, stdin io.Reader, stdout io.Writer) (string, error) {
	if !devsend.ValidPrivateKey(req.Key) {
		return "", fmt.Errorf("genesis private key must be 64 hexadecimal characters")
	}
	if req.Amount == nil || req.Amount.Sign() <= 0 {
		return "", fmt.Errorf("amount must be a positive number of WYRD")
	}
	if !devsend.ValidAccount(req.Target) {
		return "", fmt.Errorf("invalid target account ID")
	}

	// Confirm the deployment identity before any signing or submission.
	version, err := client.RPC("version", nil)
	if err != nil {
		return "", err
	}
	network, _ := version["network"].(string)
	if network != identity.name {
		return "", fmt.Errorf("refusing to send: expected the %s network, RPC reports network %q", identity.name, network)
	}
	identifier, _ := version["network_identifier"].(string)
	if !strings.EqualFold(identifier, identity.hash) {
		return "", fmt.Errorf("refusing to send: unexpected network identifier %q; expected %s", identifier, identity.hash)
	}

	// Verify the operator-supplied key controls the genesis account before
	// anything is signed.
	account, err := AccountFromPrivateKey(req.Key)
	if err != nil {
		return "", err
	}
	if account != identity.account {
		return "", fmt.Errorf("refusing to send: the supplied private key controls %s, not the %s genesis account %s", account, identity.name, identity.account)
	}

	validated, err := client.RPC("validate_account_number", map[string]any{"account": req.Target})
	if err != nil {
		return "", err
	}
	if valid, _ := validated["valid"].(string); valid != "1" {
		return "", fmt.Errorf("invalid target account checksum")
	}

	info, err := client.RPC("account_info", map[string]any{
		"account":        identity.account,
		"representative": "true",
	})
	if err != nil {
		return "", err
	}
	balance, _ := info["balance"].(string)
	balanceInt, ok := new(big.Int).SetString(balance, 10)
	if !ok || balanceInt.Sign() < 0 {
		return "", fmt.Errorf("node returned an invalid genesis balance")
	}
	if req.Amount.Cmp(balanceInt) > 0 {
		return "", fmt.Errorf("insufficient funds in the genesis account (balance %s raw units)", balance)
	}

	if !req.AssumeYes {
		fmt.Fprintf(stdout, "About to send from the genesis account on the %s network:\n"+
			"  RPC endpoint:        %s\n"+
			"  network:             %s\n"+
			"  network identifier:  %s\n"+
			"  genesis account:     %s\n"+
			"  genesis balance:     %s raw units\n"+
			"  recipient:           %s\n"+
			"  amount:              %s WYRD (%s raw units)\n",
			network, req.RPCURL, network, identifier, identity.account, balance, req.Target, req.AmountText, req.Amount)
		fmt.Fprintf(stdout, "Type %q to continue: ", confirmationWord)
		reader := bufio.NewReader(stdin)
		line, readErr := reader.ReadString('\n')
		if readErr != nil && line == "" {
			return "", fmt.Errorf("confirmation aborted: %w", readErr)
		}
		if strings.TrimSpace(line) != confirmationWord {
			return "", fmt.Errorf("confirmation aborted: expected %q", confirmationWord)
		}
	}

	return devsend.SendWithKeyForNetwork(client, req.Target, req.Amount, req.Key, identity.account, identity.name, identity.hash)
}

type networkConfig struct {
	name    string
	hash    string
	account string
	port    int
}

func networkIdentity(name string) (networkConfig, error) {
	if name == "" || name == "dev" {
		return networkConfig{name: "dev", hash: GenesisHash, account: devsend.GenesisAccount, port: DefaultRPCPort}, nil
	}
	if name == "beta" {
		return networkConfig{name: "beta", hash: BetaGenesisHash, account: BetaGenesisAccount, port: BetaDefaultRPCPort}, nil
	}
	return networkConfig{}, fmt.Errorf("unsupported network %q; choose dev or beta", name)
}

// publicKeyFromSeed derives the ed25519 public key the way this ledger's
// node does: BLAKE2b-512 of the seed, RFC 8032 clamping, then scalar
// multiplication of the base point.
func publicKeyFromSeed(seed []byte) ([]byte, error) {
	digest := blake2b.Sum512(seed)
	scalarBytes := [32]byte{}
	copy(scalarBytes[:], digest[:32])
	scalarBytes[0] &= 248
	scalarBytes[31] &= 127
	scalarBytes[31] |= 64

	// Reduce the clamped scalar modulo the group order, then hand it to the
	// curve library as canonical little-endian bytes.
	value := new(big.Int).SetBytes(reverseBytes(scalarBytes[:]))
	value.Mod(value, curveOrder())
	littleEndian := make([]byte, 32)
	remaining := new(big.Int).Set(value)
	mask := big.NewInt(0xff)
	for i := 0; i < 32; i++ {
		littleEndian[i] = byte(new(big.Int).And(remaining, mask).Int64())
		remaining.Rsh(remaining, 8)
	}
	scalar := new(edwards25519.Scalar)
	if _, err := scalar.SetCanonicalBytes(littleEndian); err != nil {
		return nil, fmt.Errorf("cannot derive the genesis account from this private key")
	}
	var point edwards25519.Point
	point.ScalarBaseMult(scalar)
	publicKey := point.Bytes()
	if len(publicKey) != 32 {
		return nil, fmt.Errorf("cannot derive the genesis account from this private key")
	}
	return publicKey, nil
}

var order *big.Int

func curveOrder() *big.Int {
	if order == nil {
		order = new(big.Int)
		order.SetString("1000000000000000000000000000000014def9dea2f79cd65812631a5cf5d3ed", 16)
	}
	return order
}

func decodePrivateKey(key string) ([]byte, error) {
	if len(key) != 64 {
		return nil, fmt.Errorf("genesis private key must be 64 hexadecimal characters")
	}
	seed, err := decodeHex(key)
	if err != nil || len(seed) != 32 {
		return nil, fmt.Errorf("genesis private key must be 64 hexadecimal characters")
	}
	return seed, nil
}

func decodeHex(value string) ([]byte, error) {
	decoded := make([]byte, 0, len(value)/2)
	for i := 0; i < len(value); i += 2 {
		high, highErr := nibble(value[i])
		low, lowErr := nibble(value[i+1])
		if highErr != nil || lowErr != nil {
			return nil, fmt.Errorf("invalid hexadecimal character")
		}
		decoded = append(decoded, high<<4|low)
	}
	return decoded, nil
}

func nibble(char byte) (byte, error) {
	switch {
	case char >= '0' && char <= '9':
		return char - '0', nil
	case char >= 'a' && char <= 'f':
		return char - 'a' + 10, nil
	case char >= 'A' && char <= 'F':
		return char - 'A' + 10, nil
	default:
		return 0, fmt.Errorf("invalid hexadecimal character")
	}
}

const accountAlphabet = "13456789abcdefghijkmnopqrstuwxyz"

// accountFromPublicKey renders a compressed ed25519 public key as a WYRD
// account ID: 4 version bits, 256 key bits, and a 40-bit BLAKE2b-5 checksum,
// base32-encoded with the Nano alphabet.
func accountFromPublicKey(publicKey []byte) string {
	hash, _ := blake2b.New(5, nil)
	_, _ = hash.Write(publicKey)
	checksum := hash.Sum(nil)
	for left, right := 0, len(checksum)-1; left < right; left, right = left+1, right-1 {
		checksum[left], checksum[right] = checksum[right], checksum[left]
	}
	bits := make([]byte, 0, 300)
	bits = append(bits, 0, 0, 0, 0)
	for _, group := range [][]byte{publicKey, checksum} {
		for _, value := range group {
			for shift := 7; shift >= 0; shift-- {
				bits = append(bits, (value>>uint(shift))&1)
			}
		}
	}
	var account strings.Builder
	for i := 0; i < 60; i++ {
		var value byte
		for bit := 0; bit < 5; bit++ {
			value = value<<1 | bits[i*5+bit]
		}
		account.WriteByte(accountAlphabet[value])
	}
	return "wyrd_" + account.String()
}

func reverseBytes(value []byte) []byte {
	reversed := make([]byte, len(value))
	for i := range value {
		reversed[len(value)-1-i] = value[i]
	}
	return reversed
}
