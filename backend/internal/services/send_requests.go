package services

import (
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
	e, err := t.get(id, true)
	if err != nil {
		return err
	}
	t.mu.Lock()
	if e.status != "pending" {
		t.mu.Unlock()
		return ErrSendRequestUnavailable
	}
	t.mu.Unlock()
	t.mu.Lock()
	if e.watchers >= t.maxWatchers {
		t.mu.Unlock()
		return ErrSendRequestUnavailable
	}
	e.watchers++
	t.mu.Unlock()
	defer func() { t.mu.Lock(); e.watchers--; t.mu.Unlock() }()
	for {
		t.mu.Lock()
		status := e.status
		ch := e.changed
		expiry := e.expires
		t.mu.Unlock()
		if status != "pending" {
			return emit(status)
		}
		timer := time.NewTimer(time.Until(expiry))
		select {
		case <-ch:
			timer.Stop()
		case <-timer.C:
			t.finish(id, "timeout")
		}
	}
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
func (t *SendRequestTracker) finish(id, status string) {
	e, err := t.get(id, false)
	if err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.status == "pending" {
		e.status = status
		close(e.changed)
		e.changed = make(chan struct{})
	}
}
