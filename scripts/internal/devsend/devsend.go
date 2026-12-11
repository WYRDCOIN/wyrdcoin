// Package devsend provides verified WYRD sends from development or explicitly
// selected private-network genesis accounts over node JSON-RPC. User-facing
// amounts are converted to exact raw units before any signing or submission.
package devsend

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// GenesisAccount is the dev network genesis account that funds dev sends.
const GenesisAccount = "wyrd_3is3ai76y7oiurtmsmrhkdj1994dumsqa4my4w6j3gkhy1mbhdri6s8haiaa"

// GenesisHash is the dev network identity reported by node RPC version.
const GenesisHash = "BDDE75CBFB1D2ED9503F2D2C3F55C917357B4DB42139928AEEB4F71F32A54622"

const devKey = "184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD6608"

const rpcTimeout = 30 * time.Second

// MaxAmount is 2^128 − 1, the largest representable raw-unit balance.
var MaxAmount = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))

var (
	hashRe    = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	accountRe = regexp.MustCompile(`^wyrd_[13][13456789abcdefghijkmnopqrstuwxyz]{59}$`)
	digitsRe  = regexp.MustCompile(`^[0-9]+$`)
	balanceRe = regexp.MustCompile(`^[0-9]{1,39}$`)
)

// Client performs one JSON-RPC action against a node.
type Client interface {
	RPC(action string, fields map[string]any) (map[string]any, error)
}

// HTTPClient talks to a node RPC endpoint directly over loopback HTTP, with no
// proxies, redirects, or retries.
type HTTPClient struct {
	Host string
	Port int
}

// RPC posts {"action": action, ...fields} to the node and returns the decoded
// response object.
func (c *HTTPClient) RPC(action string, fields map[string]any) (map[string]any, error) {
	body := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		body[key] = value
	}
	body["action"] = action
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	client := &http.Client{
		Timeout: rpcTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	url := "http://" + net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) + "/"
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", action, response.StatusCode)
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, fmt.Errorf("%s: invalid RPC response", action)
	}
	if _, rejected := decoded["error"]; rejected {
		return nil, fmt.Errorf("%s rejected by node: %v", action, decoded["error"])
	}
	return decoded, nil
}

// WyrdRawRatio is 10^30, the number of raw units in one WYRD.
var WyrdRawRatio = new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)

// MaxDecimals is the number of fractional digits a WYRD amount may carry; it
// matches the resolution of one raw unit.
const MaxDecimals = 30

// WyrdAmount validates value as a WYRD decimal amount and converts it exactly
// to raw units. It accepts a positive whole number or a decimal with up to
// MaxDecimals fractional digits ("1", "0.5", "1.25"); the conversion uses
// big.Int arithmetic so no floating-point precision is lost.
func WyrdAmount(value string) (*big.Int, error) {
	whole, fractional, hasFraction := strings.Cut(value, ".")
	if whole == "" || !digitsRe.MatchString(whole) {
		return nil, fmt.Errorf("amount must be a positive number of WYRD")
	}
	if hasFraction && fractional != "" && (!digitsRe.MatchString(fractional) || len(fractional) > MaxDecimals) {
		return nil, fmt.Errorf("amount must be a positive number of WYRD with at most %d decimal places", MaxDecimals)
	}
	amount, ok := new(big.Int).SetString(whole, 10)
	if !ok {
		return nil, fmt.Errorf("amount must be a positive number of WYRD")
	}
	amount.Mul(amount, WyrdRawRatio)
	if hasFraction {
		padded := fractional + strings.Repeat("0", MaxDecimals-len(fractional))
		fraction, ok := new(big.Int).SetString(padded, 10)
		if !ok {
			return nil, fmt.Errorf("amount must be a positive number of WYRD")
		}
		amount.Add(amount, fraction)
	}
	if amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be a positive number of WYRD")
	}
	if amount.Cmp(MaxAmount) > 0 {
		return nil, fmt.Errorf("amount is too large; the maximum is %s WYRD", MaxWyrdAmount())
	}
	return amount, nil
}

// MaxWyrdAmount renders the largest sendable WYRD amount, floor((2^128−1)/10^30).
func MaxWyrdAmount() string {
	return new(big.Int).Quo(MaxAmount, WyrdRawRatio).String()
}

// ValidAccount reports whether account matches the account ID format.
func ValidAccount(account string) bool {
	return accountRe.MatchString(account)
}

// ValidPrivateKey reports whether key is a 64-character hexadecimal private
// key. It accepts either letter case.
func ValidPrivateKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	for _, char := range key {
		switch {
		case char >= '0' && char <= '9', char >= 'a' && char <= 'f', char >= 'A' && char <= 'F':
		default:
			return false
		}
	}
	return true
}

// Send performs the full dev send: it verifies the dev network, validates the
// target, checks the genesis account state, creates and verifies the block,
// and broadcasts it. It returns the accepted block hash.
func Send(client Client, target string, amount *big.Int) (string, error) {
	return SendWithKey(client, target, amount, devKey, GenesisAccount)
}

// SendWithKey performs the same verified send with an explicit genesis key and
// account. key must be a 64-digit hexadecimal private key; account must match
// the account the key controls. The key is never included in error messages.
func SendWithKey(client Client, target string, amount *big.Int, key, account string) (string, error) {
	return SendWithKeyForNetwork(client, target, amount, key, account, "dev", GenesisHash)
}

// SendWithKeyForNetwork sends from a supplied network's genesis account only
// after verifying both the network name and exact genesis identifier.
func SendWithKeyForNetwork(client Client, target string, amount *big.Int, key, account, network, genesisHash string) (string, error) {
	if !ValidPrivateKey(key) {
		return "", fmt.Errorf("genesis private key must be 64 hexadecimal characters")
	}
	if !accountRe.MatchString(account) {
		return "", fmt.Errorf("genesis account ID is invalid")
	}
	if err := requireNetworkIdentity(client, network, genesisHash); err != nil {
		return "", err
	}
	validated, err := client.RPC("validate_account_number", map[string]any{"account": target})
	if err != nil {
		return "", err
	}
	if validValue(validated["valid"]) != "1" {
		return "", fmt.Errorf("invalid target account checksum")
	}

	info, err := client.RPC("account_info", map[string]any{
		"account":        account,
		"representative": "true",
	})
	if err != nil {
		return "", err
	}
	frontier := getText(info, "frontier")
	representative := getText(info, "representative")
	balance := getText(info, "balance")
	balanceInt, balanceOK := new(big.Int).SetString(balance, 10)
	if !hashRe.MatchString(frontier) || frontier == strings.Repeat("0", 64) ||
		!accountRe.MatchString(representative) || !balanceRe.MatchString(balance) ||
		!balanceOK || balanceInt.Cmp(MaxAmount) > 0 {
		return "", fmt.Errorf("node returned invalid genesis account state")
	}
	if amount.Cmp(balanceInt) > 0 {
		return "", fmt.Errorf("insufficient funds in the genesis account")
	}
	nextBalance := new(big.Int).Sub(balanceInt, amount).String()

	signed, err := client.RPC("block_create", map[string]any{
		"type":           "state",
		"json_block":     "true",
		"key":            key,
		"previous":       frontier,
		"representative": representative,
		"balance":        nextBalance,
		"link":           target,
	})
	if err != nil {
		return "", err
	}
	expectedHash := getText(signed, "hash")
	block, isObject := signed["block"].(map[string]any)
	if !isObject {
		return "", fmt.Errorf("node returned no JSON block")
	}
	keys, err := client.RPC("account_key", map[string]any{"account": target})
	if err != nil {
		return "", err
	}
	expectedLink := getText(keys, "key")

	expected := map[string]string{
		"account":         account,
		"previous":        frontier,
		"representative":  representative,
		"balance":         nextBalance,
		"type":            "state",
		"link":            expectedLink,
		"link_as_account": target,
	}
	mismatches := map[string][2]any{}
	for field, want := range expected {
		got, present := block[field]
		if !present {
			mismatches[field] = [2]any{nil, want}
			continue
		}
		if text, ok := got.(string); !ok || text != want {
			mismatches[field] = [2]any{got, want}
		}
	}
	if !hashRe.MatchString(expectedHash) || len(mismatches) > 0 {
		return "", fmt.Errorf("node returned an unexpected block (field: actual, expected): %v", mismatches)
	}

	result, err := client.RPC("process", map[string]any{
		"subtype":    "send",
		"json_block": "true",
		"block":      block,
	})
	if err != nil {
		return "", err
	}
	if hashValue(result["hash"]) != expectedHash {
		return "", fmt.Errorf("node did not return the expected hash")
	}
	return expectedHash, nil
}

// requireNetworkIdentity refuses to send unless the node reports both the
// expected network name and the exact genesis block identifier.
func requireNetworkIdentity(client Client, expectedNetwork, expectedHash string) error {
	version, err := client.RPC("version", nil)
	if err != nil {
		return err
	}
	network, present := version["network"]
	if !present {
		return fmt.Errorf("refusing to send: expected %s network, RPC reports %s", expectedNetwork, pythonRepr(nil))
	}
	if text, ok := network.(string); !ok || text != expectedNetwork {
		return fmt.Errorf("refusing to send: expected %s network, RPC reports %s", expectedNetwork, pythonRepr(network))
	}
	identifier := getText(version, "network_identifier")
	if !strings.EqualFold(identifier, expectedHash) {
		return fmt.Errorf("refusing to send: unexpected %s network identifier %q", expectedNetwork, identifier)
	}
	return nil
}

// getText mirrors the Python original's dict.get(field, ""): missing keys and
// non-string values both yield "", which the subsequent validation checks
// reject.
func getText(data map[string]any, key string) string {
	if text, ok := data[key].(string); ok {
		return text
	}
	return ""
}

// validValue renders an RPC response value the way the Python original's
// `!= "1"` comparison sees it: strings compare as-is, other values never
// equal "1".
func validValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

// hashValue mirrors the Python original's `result.get("hash") != expected`
// comparison: only a string equal to the expected hash passes.
func hashValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

// pythonRepr formats a value the way Python's repr() would for the error
// messages the original prints.
func pythonRepr(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case string:
		return "'" + strings.ReplaceAll(typed, "'", "\\'") + "'"
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	default:
		return fmt.Sprintf("%v", value)
	}
}
