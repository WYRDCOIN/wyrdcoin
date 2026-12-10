package wyrdcoin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// defaultHTTPTimeout bounds a single backend request. The bot's interaction
// context is shorter, so this is a safety net for callers without a deadline.
const defaultHTTPTimeout = 10 * time.Second

// maxResponseBytes bounds the response body the client reads.
const maxResponseBytes = 1 << 20

// HTTPClient is the production wyrdcoin.Client backed by the WYRDCOIN
// backend HTTP API. Endpoint paths are relative to BaseURL: point
// BaseURL at the backend directly (for example http://127.0.0.1:8080) or at
// the NGINX-prefixed public surface (for example https://host/api).
//
// The balance endpoints are public (balances are public ledger data, see
// docs/BALANCE_PRIVACY.md) and are keyed by Discord user ID, so the bot only
// ever asks for the invoking user's own balance.
type HTTPClient struct {
	baseURL *url.URL
	http    *http.Client
}

// NewHTTPClient builds an HTTP client for the backend at baseURL. A nil
// httpClient uses one with the default timeout.
func NewHTTPClient(baseURL string, httpClient *http.Client) (*HTTPClient, error) {
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || base == nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("invalid wyrdcoin API base URL %q", baseURL)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &HTTPClient{baseURL: base, http: httpClient}, nil
}

// ResolveAccount implements Client by resolving the public account address
// endpoint (GET /users/{discordId}/account).
func (c *HTTPClient) ResolveAccount(ctx context.Context, discordUserID string) (Account, error) {
	var out struct {
		Account string `json:"account"`
	}
	if err := c.getJSON(ctx, discordUserID, "account", &out); err != nil {
		return Account{}, err
	}
	id := strings.TrimSpace(out.Account)
	if id == "" {
		return Account{}, errors.New("wyrdcoin account response is missing an account")
	}
	return Account{ID: id}, nil
}

// GetUserBalance implements Client by querying the public balance endpoint
// (GET /users/{discordId}/balance). Amounts are validated as exact decimal
// raw-unit strings and kept as strings; nothing is parsed into a float.
func (c *HTTPClient) GetUserBalance(ctx context.Context, discordUserID string) (UserBalance, error) {
	var out struct {
		Account  string `json:"account"`
		Balance  string `json:"balance"`
		Incoming string `json:"incoming"`
		Total    string `json:"total"`
	}
	if err := c.getJSON(ctx, discordUserID, "balance", &out); err != nil {
		return UserBalance{}, err
	}
	account := strings.TrimSpace(out.Account)
	if account == "" {
		return UserBalance{}, errors.New("wyrdcoin balance response is missing an account")
	}
	for _, amount := range []struct{ name, value string }{
		{"balance", out.Balance},
		{"incoming", out.Incoming},
		{"total", out.Total},
	} {
		if !rawDigits(amount.value) {
			return UserBalance{}, fmt.Errorf("wyrdcoin balance response has an invalid %s amount %q", amount.name, amount.value)
		}
	}
	// Cross-check total against exact integer arithmetic so a malformed
	// response cannot show the user a wrong total.
	balance, _ := new(big.Int).SetString(out.Balance, 10)
	incoming, _ := new(big.Int).SetString(out.Incoming, 10)
	total, _ := new(big.Int).SetString(out.Total, 10)
	if balance == nil || incoming == nil || total == nil || new(big.Int).Add(balance, incoming).Cmp(total) != 0 {
		return UserBalance{}, errors.New("wyrdcoin balance response total does not match balance + incoming")
	}
	return UserBalance{
		AccountID: account,
		Balance:   out.Balance,
		Incoming:  out.Incoming,
		Total:     out.Total,
	}, nil
}

// CreateSendIntent is not implemented yet; the send flow lands with the
// web-wallet confirmation task.
func (*HTTPClient) CreateSendIntent(context.Context, string, SendRequest) (SendIntent, error) {
	return SendIntent{}, ErrNotImplemented
}

// getJSON performs GET {baseURL}/users/{discordUserID}/{suffix} and decodes
// the JSON response into out. 404 responses map to ErrUserNotFound.
func (c *HTTPClient) getJSON(ctx context.Context, discordUserID, suffix string, out any) error {
	if strings.TrimSpace(discordUserID) == "" {
		return errors.New("discord user ID is required")
	}
	target := c.baseURL.JoinPath("users", discordUserID, suffix)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("query wyrdcoin API %s: %w", target.Path, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrUserNotFound
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("query wyrdcoin API %s: unexpected status %d: %s", target.Path, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(out); err != nil {
		return fmt.Errorf("decode wyrdcoin API %s response: %w", target.Path, err)
	}
	return nil
}

// rawDigits reports whether value is a non-empty string of decimal digits,
// mirroring the backend's raw-unit amount convention.
func rawDigits(value string) bool {
	return value != "" && len(value) <= 40 && strings.Trim(value, "0123456789") == ""
}
