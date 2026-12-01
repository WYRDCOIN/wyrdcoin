package middleware

import (
	"container/list"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/wyrdcoin/backend/internal/errors"
)

// RateLimiter shares a token bucket across wrapped routes for each direct peer IP.
// It bounds the number of tracked peers and needs no background cleanup.
// A RateLimiter must not be copied after first use.
type RateLimiter struct {
	burst          int
	refillInterval time.Duration
	capacity       time.Duration
	maxClients     int
	now            func() time.Time

	mu      sync.Mutex
	clients map[netip.Addr]*list.Element
	recent  list.List // ordered by last accepted request, newest first
}

type rateBucket struct {
	peer   netip.Addr
	fullAt time.Time
}

// NewRateLimiter creates a limiter with initially full buckets of burst tokens.
// Each accepted request spends one token, and one token refills per refillInterval.
// If maxClients is reached, a new peer can replace the least recently accepted
// peer only once that peer's bucket is full; otherwise the new peer gets a 429.
func NewRateLimiter(burst int, refillInterval time.Duration, maxClients int) (*RateLimiter, error) {
	if burst <= 0 || refillInterval <= 0 || maxClients <= 0 {
		return nil, fmt.Errorf("rate limiter requires a positive burst, refill interval, and client limit")
	}
	const maxDuration = time.Duration(1<<63 - 1)
	if time.Duration(burst) > maxDuration/refillInterval {
		return nil, fmt.Errorf("rate limiter refill window exceeds maximum duration")
	}
	return &RateLimiter{
		burst: burst, refillInterval: refillInterval, capacity: time.Duration(burst) * refillInterval,
		maxClients: maxClients, now: time.Now, clients: make(map[netip.Addr]*list.Element),
	}, nil
}

// Wrap sets X-RateLimit-Limit (burst size) and X-RateLimit-Remaining (whole
// tokens left). Rejections return JSON with status 429 and Retry-After in seconds.
// Forwarded headers are ignored; behind a proxy this limits the proxy's IP.
func (l *RateLimiter) Wrap(next http.Handler) http.Handler {
	limit := strconv.Itoa(l.burst)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remaining, retry := l.take(peerIP(r.RemoteAddr))
		w.Header().Set("X-RateLimit-Limit", limit)
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if retry > 0 {
			seconds := retry / time.Second
			if retry%time.Second != 0 {
				seconds++
			}
			w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
			w.Header().Set("Cache-Control", "no-store")
			errors.WriteHTTP(w, errors.New("rate limit exceeded", http.StatusTooManyRequests))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (l *RateLimiter) take(peer netip.Addr) (remaining int, retry time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	entry := l.clients[peer]
	if entry == nil {
		if len(l.clients) == l.maxClients {
			oldest := l.recent.Back()
			bucket := oldest.Value.(*rateBucket)
			if wait := bucket.fullAt.Sub(now); wait > 0 {
				return 0, wait
			}
			delete(l.clients, bucket.peer)
			l.recent.Remove(oldest)
		}
		entry = l.recent.PushFront(&rateBucket{peer: peer, fullAt: now})
		l.clients[peer] = entry
	}

	bucket := entry.Value.(*rateBucket)
	// Time until full represents spent capacity. Each accepted request moves
	// that deadline forward by one refill interval, retaining fractional credit.
	spent := max(bucket.fullAt.Sub(now), 0)
	if available := l.capacity - spent; available < l.refillInterval {
		return 0, l.refillInterval - available
	}
	spent += l.refillInterval
	bucket.fullAt = now.Add(spent)
	l.recent.MoveToFront(entry)
	return int((l.capacity - spent) / l.refillInterval), 0
}

func peerIP(remoteAddr string) netip.Addr {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		remoteAddr = host
	}
	ip, err := netip.ParseAddr(remoteAddr)
	if err != nil {
		return netip.Addr{} // malformed or missing addresses share one bucket
	}
	return ip.WithZone("").Unmap()
}
