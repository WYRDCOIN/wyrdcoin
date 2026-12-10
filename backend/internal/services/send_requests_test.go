package services

import (
	"sync"
	"testing"
	"time"
)

func TestSendRequestTrackerTransitionsAndRejectsReplay(t *testing.T) {
	tracker := NewSendRequestTracker()
	got := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- tracker.Watch("abc_1", func(s string) error { got <- s; return nil }) }()
	deadline := time.Now().Add(time.Second)
	for {
		tracker.mu.Lock()
		_, ok := tracker.entries["abc_1"]
		tracker.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("watch did not register")
		}
		time.Sleep(time.Millisecond)
	}
	tracker.Finish("abc_1", "submitted")
	select {
	case status := <-got:
		if status != "submitted" {
			t.Fatalf("status=%s", status)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
	<-done
	if err := tracker.Watch("abc_1", func(string) error { return nil }); err == nil {
		t.Fatal("replay allowed")
	}
}
func TestSendRequestTrackerExpiryAndCompletedIDs(t *testing.T) {
	tracker := NewSendRequestTracker()
	tracker.ttl = 20 * time.Millisecond
	got := make(chan string, 2)
	done := make(chan error, 1)
	go func() { done <- tracker.Watch("expires", func(s string) error { got <- s; return nil }) }()
	select {
	case status := <-got:
		if status != "timeout" {
			t.Fatalf("status=%q, want timeout", status)
		}
	case <-time.After(time.Second):
		t.Fatal("watch did not emit timeout")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case status := <-got:
		t.Fatalf("duplicate event %q", status)
	default:
	}
	completed := NewSendRequestTracker()
	if _, err := completed.get("completed", true); err != nil {
		t.Fatal(err)
	}
	completed.Finish("completed", "submitted")
	if err := completed.Watch("completed", func(string) error { return nil }); err != ErrSendRequestUnavailable {
		t.Fatalf("completed ID replay: %v", err)
	}
}

func TestSendRequestTrackerMaxWatchers(t *testing.T) {
	tracker := NewSendRequestTracker()
	tracker.maxWatchers = 1
	first := make(chan error, 1)
	go func() { first <- tracker.Watch("watchers", func(string) error { return nil }) }()
	deadline := time.Now().Add(time.Second)
	for {
		tracker.mu.Lock()
		registered := tracker.entries["watchers"] != nil && tracker.entries["watchers"].watchers == 1
		tracker.mu.Unlock()
		if registered {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first watcher did not register")
		}
		time.Sleep(time.Millisecond)
	}
	if err := tracker.Watch("watchers", func(string) error { return nil }); err != ErrSendRequestUnavailable {
		t.Fatalf("second watcher error=%v", err)
	}
	tracker.Finish("watchers", "submitted")
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

func TestSendRequestTrackerConcurrentAndBounds(t *testing.T) {
	tracker := NewSendRequestTracker()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := tracker.Watch("shared", func(string) error { return nil })
			if err != nil && err != ErrSendRequestUnavailable {
				t.Errorf("Watch: %v", err)
			}
		}()
	}
	time.Sleep(10 * time.Millisecond)
	tracker.Finish("shared", "rejected")
	wg.Wait()
	if _, err := tracker.get("bad id", true); err == nil {
		t.Fatal("invalid ID accepted")
	}
	tracker = NewSendRequestTracker()
	tracker.max = 1
	if _, err := tracker.get("one", true); err != nil {
		t.Fatal(err)
	}
	if _, err := tracker.get("two", true); err == nil {
		t.Fatal("capacity exceeded")
	}
}
