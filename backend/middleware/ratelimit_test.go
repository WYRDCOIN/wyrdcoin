package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestLimiter(t *testing.T, burst int, refill time.Duration, maxClients int) (*RateLimiter, *time.Time) {
	t.Helper()
	limiter, err := NewRateLimiter(burst, refill, maxClients)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(0, 0)
	limiter.now = func() time.Time { return now }
	return limiter, &now
}

func rateLimitRequest(handler http.Handler, remoteAddr, forwarded string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = remoteAddr
	request.Header.Set("X-Forwarded-For", forwarded)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestRateLimiterRefillsAndSetsHeaders(t *testing.T) {
	limiter, now := newTestLimiter(t, 2, 1500*time.Millisecond, 10)
	calls := 0
	handler := limiter.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		advance   time.Duration
		status    int
		remaining string
		retry     string
	}{
		{0, http.StatusNoContent, "1", ""},
		{0, http.StatusNoContent, "0", ""},
		{0, http.StatusTooManyRequests, "0", "2"},
		{time.Second, http.StatusTooManyRequests, "0", "1"},
		{500 * time.Millisecond, http.StatusNoContent, "0", ""},
		{0, http.StatusTooManyRequests, "0", "2"},
		{time.Hour, http.StatusNoContent, "1", ""},
	} {
		*now = now.Add(tc.advance)
		res := rateLimitRequest(handler, "192.0.2.1:1000", "")
		if res.Code != tc.status || res.Header().Get("X-RateLimit-Limit") != "2" ||
			res.Header().Get("X-RateLimit-Remaining") != tc.remaining || res.Header().Get("Retry-After") != tc.retry {
			t.Fatalf("at %v: got status %d and headers %v, want %+v", *now, res.Code, res.Header(), tc)
		}
		if res.Code == http.StatusTooManyRequests {
			var body struct{ Message string }
			if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || body.Message != "rate limit exceeded" ||
				res.Header().Get("Content-Type") != "application/json" || res.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("invalid error response: headers %v, body %s", res.Header(), res.Body.String())
			}
		}
	}
	if calls != 4 {
		t.Errorf("downstream called %d times, want 4", calls)
	}
}

func TestRateLimiterKeysByPeerIP(t *testing.T) {
	limiter, _ := newTestLimiter(t, 1, time.Second, 10)
	handler := limiter.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		addr, forwarded string
		status          int
	}{
		{"192.0.2.1:1000", "", http.StatusNoContent},
		{"192.0.2.1:2000", "198.51.100.1", http.StatusTooManyRequests},
		{"[::ffff:192.0.2.1]:1000", "", http.StatusTooManyRequests},
		{"192.0.2.2:1000", "198.51.100.1", http.StatusNoContent},
		{"[2001:db8::1]:1000", "", http.StatusNoContent},
		{"[2001:db8:0:0:0:0:0:1]:2000", "", http.StatusTooManyRequests},
		{"", "", http.StatusNoContent},
		{"invalid", "", http.StatusTooManyRequests},
	} {
		if res := rateLimitRequest(handler, tc.addr, tc.forwarded); res.Code != tc.status {
			t.Errorf("peer %q: got status %d, want %d", tc.addr, res.Code, tc.status)
		}
	}
}

func TestRateLimiterBoundsTrackedPeersWithoutResettingSpentTokens(t *testing.T) {
	limiter, now := newTestLimiter(t, 1, time.Second, 2)
	first := peerIP("192.0.2.1:1000")
	second := peerIP("192.0.2.2:1000")
	third := peerIP("192.0.2.3:1000")
	limiter.take(first)
	*now = now.Add(500 * time.Millisecond)
	limiter.take(second)
	if _, retry := limiter.take(third); retry != 500*time.Millisecond {
		t.Fatalf("retry with full client table = %v, want 500ms", retry)
	}
	*now = now.Add(500 * time.Millisecond)
	if _, retry := limiter.take(third); retry != 0 {
		t.Fatalf("third peer should be admitted when first peer's bucket refills, got retry %v", retry)
	}
	if len(limiter.clients) != 2 || limiter.clients[first] != nil {
		t.Fatal("expected the refilled peer to be replaced without growing the table")
	}
	if _, retry := limiter.take(second); retry != 500*time.Millisecond {
		t.Errorf("second peer's retry = %v, want 500ms", retry)
	}
}

func TestRateLimiterConcurrentRequests(t *testing.T) {
	const burst = 5
	limiter, _ := newTestLimiter(t, burst, time.Second, 10)
	var calls atomic.Int32
	handler := limiter.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() { rateLimitRequest(handler, "192.0.2.1:1000", "") })
	}
	wg.Wait()
	if got := calls.Load(); got != burst {
		t.Errorf("downstream called %d times, want %d", got, burst)
	}
}

func TestNewRateLimiterRejectsInvalidSettings(t *testing.T) {
	for _, tc := range []struct {
		burst, maxClients int
		refill            time.Duration
	}{
		{0, 1, time.Second},
		{1, 0, time.Second},
		{1, 1, 0},
		{2, 1, 1 << 62},
	} {
		if _, err := NewRateLimiter(tc.burst, tc.refill, tc.maxClients); err == nil {
			t.Errorf("accepted invalid settings %+v", tc)
		}
	}
}
