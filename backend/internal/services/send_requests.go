package services

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"time"
)

// SendRequestTracker bounds short-lived submit-status rendezvous.
type SendRequestTracker struct {
	mu          sync.Mutex
	entries     map[string]*sendRequest
	ttl         time.Duration
	max         int
	maxWatchers int
}
type sendRequest struct {
	status   string
	expires  time.Time
	watchers int
	changed  chan struct{}
}

// SendRequestSubscription is a registered watcher for one request ID.
type SendRequestSubscription struct {
	tracker *SendRequestTracker
	entry   *sendRequest
	once    sync.Once
}

// Subscribe registers a bounded watcher before any response headers are sent.
func (t *SendRequestTracker) Subscribe(id string) (*SendRequestSubscription, error) {
	e, err := t.get(id, true)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.status != "pending" || e.watchers >= t.maxWatchers {
		return nil, ErrSendRequestUnavailable
	}
	e.watchers++
	return &SendRequestSubscription{tracker: t, entry: e}, nil
}

// Close releases one watcher slot.
func (s *SendRequestSubscription) Close() {
	if s == nil || s.tracker == nil || s.entry == nil {
		return
	}
	s.once.Do(func() {
		s.tracker.mu.Lock()
		s.entry.watchers--
		s.tracker.mu.Unlock()
	})
}

// Wait blocks until submission outcome, tracker expiry, or caller cancellation.
func (s *SendRequestSubscription) Wait(ctx context.Context) (string, error) {
	if s == nil || s.tracker == nil || s.entry == nil {
		return "", ErrSendRequestUnavailable
	}
	t, e := s.tracker, s.entry
	for {
		t.mu.Lock()
		status, changed, expiry := e.status, e.changed, e.expires
		t.mu.Unlock()
		if status != "pending" {
			return status, nil
		}
		d := time.Until(expiry)
		if d <= 0 {
			t.mu.Lock()
			if e.status == "pending" {
				e.status = "timeout"
				close(e.changed)
				e.changed = make(chan struct{})
			}
			t.mu.Unlock()
			continue
		}
		timer := time.NewTimer(d)
		select {
		case <-changed:
			timer.Stop()
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		}
	}
}

var sendRequestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var ErrSendRequestUnavailable = errors.New("send request unavailable")

func NewSendRequestTracker() *SendRequestTracker {
	return &SendRequestTracker{entries: map[string]*sendRequest{}, ttl: 3 * time.Minute, max: 10000, maxWatchers: 100}
}
func (t *SendRequestTracker) get(id string, create bool) (*sendRequest, error) {
	if t == nil || !sendRequestIDPattern.MatchString(id) {
		return nil, ErrSendRequestUnavailable
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	for key, e := range t.entries {
		if now.After(e.expires) {
			if e.status == "pending" {
				e.status = "timeout"
				close(e.changed)
			}
			delete(t.entries, key)
		}
	}
	if e := t.entries[id]; e != nil {
		return e, nil
	}
	if !create || len(t.entries) >= t.max {
		return nil, ErrSendRequestUnavailable
	}
	e := &sendRequest{status: "pending", expires: now.Add(t.ttl), changed: make(chan struct{})}
	t.entries[id] = e
	return e, nil
}

// Watch creates an entry deterministically before submit, waits for final state or TTL.
func (t *SendRequestTracker) Watch(id string, emit func(string) error) error {
	subscription, err := t.Subscribe(id)
	if err != nil {
		return err
	}
	defer subscription.Close()
	status, err := subscription.Wait(context.Background())
	if err != nil {
		return err
	}
	return emit(status)
}

// Finish transitions a known pending ID exactly once; unknown IDs aren't allocated by submit.
func (t *SendRequestTracker) Finish(id, status string) {
	if status != "submitted" && status != "rejected" {
		return
	}
	e, err := t.get(id, false)
	if err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.status == "pending" && time.Now().Before(e.expires) {
		e.status = status
		close(e.changed)
		e.changed = make(chan struct{})
	}
}
