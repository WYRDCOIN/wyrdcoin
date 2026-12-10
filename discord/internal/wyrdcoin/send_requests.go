package wyrdcoin

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// WatchSendRequest connects to SSE and returns only after the backend has established its tracker entry.
func (c *HTTPClient) WatchSendRequest(ctx context.Context, id string) (<-chan string, error) {
	target := c.baseURL.JoinPath("send-requests", url.PathEscape(id), "events")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	// The regular client has a short request timeout for JSON APIs. SSE
	// intentionally remains open for the backend's three-minute TTL, so use
	// the same transport with no client-wide timeout; ctx still bounds it.
	streamClient := *c.http
	streamClient.Timeout = 0
	resp, err := streamClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("send request SSE returned %s", resp.Status)
	}
	events := make(chan string, 1)
	go func() {
		defer close(events)
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 4096), 64*1024)
		event := ""
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event:") {
				event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			}
			if line == "" && event != "" {
				events <- event
				return
			}
		}
	}()
	return events, nil
}

const SendRequestWaitLimit = 3 * time.Minute
