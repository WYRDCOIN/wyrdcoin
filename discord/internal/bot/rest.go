package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// restBaseURL is the Discord REST API v10 base URL. It is a var so tests
// can point it at an httptest server.
var restBaseURL = "https://discord.com/api/v10"

// restClient posts interaction responses to the Discord REST API.
type restClient struct {
	token string
	http  *http.Client
}

func newRESTClient(token string) *restClient {
	return &restClient{
		token: token,
		http:  &http.Client{Timeout: 15 * time.Second},
	}
}

// gatewayURLResponse is the subset of GET /gateway/bot the bot needs.
type gatewayURLResponse struct {
	URL string `json:"url"`
}

type applicationResponse struct {
	ID string `json:"id"`
}

func (c *restClient) fetchApplicationID(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, restBaseURL+"/oauth2/applications/@me", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bot "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", apiError("GET current application", resp)
	}
	var application applicationResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&application); err != nil {
		return "", err
	}
	if !validDiscordID(application.ID) {
		return "", fmt.Errorf("current application response has an invalid ID")
	}
	return application.ID, nil
}

func (c *restClient) registerCommands(ctx context.Context, applicationID, guildID string, definitions []applicationCommandDefinition) error {
	if !validDiscordID(applicationID) {
		return fmt.Errorf("invalid Discord application ID")
	}
	path := fmt.Sprintf("/applications/%s/commands", applicationID)
	scope := "global"
	if guildID != "" {
		if !validDiscordID(guildID) {
			return fmt.Errorf("invalid Discord guild ID")
		}
		path = fmt.Sprintf("/applications/%s/guilds/%s/commands", applicationID, guildID)
		scope = "guild " + guildID
	}
	return c.interactionRequest(ctx, http.MethodPut, restBaseURL+path, definitions, "register "+scope+" application commands")
}

func validDiscordID(id string) bool {
	if len(id) < 17 || len(id) > 20 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// fetchGatewayURL returns the gateway WebSocket endpoint for the bot.
func (c *restClient) fetchGatewayURL(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, restBaseURL+"/gateway/bot", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bot "+c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", apiError("GET /gateway/bot", resp)
	}

	var out gatewayURLResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", fmt.Errorf("gateway/bot response missing url")
	}
	return out.URL, nil
}

// respondToInteraction posts a message response to an interaction using
// the interaction's token.
func (c *restClient) respondToInteraction(ctx context.Context, inv Invocation, res Response) error {
	body := map[string]any{"content": res.Content}
	if res.Ephemeral {
		// Discord message flag 64 = EPHEMERAL.
		body["flags"] = 64
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}

	url := fmt.Sprintf("%s/webhooks/%s/%s/messages", restBaseURL, inv.AppID, inv.Token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return apiError("POST interaction response", resp)
	}
	return nil
}

func (c *restClient) deferInteraction(ctx context.Context, inv Invocation) error {
	return c.interactionRequest(ctx, http.MethodPost,
		fmt.Sprintf("%s/interactions/%s/%s/callback", restBaseURL, inv.InteractionID, inv.Token),
		map[string]any{"type": 5, "data": map[string]any{"flags": 64}}, "defer interaction")
}

func (c *restClient) editOriginal(ctx context.Context, inv Invocation, res Response) error {
	return c.interactionRequest(ctx, http.MethodPatch,
		fmt.Sprintf("%s/webhooks/%s/%s/messages/@original", restBaseURL, inv.AppID, inv.Token),
		map[string]any{"content": res.Content}, "edit original interaction response")
}

func (c *restClient) createFollowup(ctx context.Context, inv Invocation, res Response) error {
	return c.interactionRequest(ctx, http.MethodPost,
		fmt.Sprintf("%s/webhooks/%s/%s", restBaseURL, inv.AppID, inv.Token),
		map[string]any{"content": res.Content}, "create public interaction follow-up")
}

func (c *restClient) deleteOriginal(ctx context.Context, inv Invocation) error {
	return c.interactionRequest(ctx, http.MethodDelete,
		fmt.Sprintf("%s/webhooks/%s/%s/messages/@original", restBaseURL, inv.AppID, inv.Token),
		nil, "delete original interaction response")
}

func (c *restClient) interactionRequest(ctx context.Context, method, target string, body any, action string) error {
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return apiError(action, resp)
	}
	return nil
}

func apiError(action string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return fmt.Errorf("%s: %s %s: %s", action, resp.Request.Method, resp.Request.URL, bytes.TrimSpace(body))
}
