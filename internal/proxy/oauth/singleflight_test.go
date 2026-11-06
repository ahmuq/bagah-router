package oauth

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestWithRefreshLock_SerialisesSameConnection is the reason the lock exists:
// two callers refreshing one connection must never be inside the exchange at
// the same time, because the provider invalidates the refresh token the first
// of them uses.
func TestWithRefreshLock_SerialisesSameConnection(t *testing.T) {
	ResetRefreshSlots()
	t.Cleanup(ResetRefreshSlots)

	var inFlight int32
	var maxInFlight int32
	var exchanges int32

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := WithRefreshLock("conn-1", func() error {
				now := atomic.AddInt32(&inFlight, 1)
				for {
					prev := atomic.LoadInt32(&maxInFlight)
					if now <= prev || atomic.CompareAndSwapInt32(&maxInFlight, prev, now) {
						break
					}
				}
				atomic.AddInt32(&exchanges, 1)
				time.Sleep(2 * time.Millisecond)
				atomic.AddInt32(&inFlight, -1)
				return nil
			})
			if err != nil {
				t.Errorf("WithRefreshLock: %v", err)
			}
		}()
	}
	wg.Wait()

	if got := atomic.LoadInt32(&maxInFlight); got != 1 {
		t.Fatalf("max concurrent exchanges on one connection = %d, want 1", got)
	}
	if got := atomic.LoadInt32(&exchanges); got != 8 {
		t.Fatalf("exchanges = %d, want 8 (the lock serialises, it must not collapse callers)", got)
	}
}

// TestWithRefreshLock_IndependentConnections proves the slot is per connection:
// a slow refresh on one account must not hold up another.
func TestWithRefreshLock_IndependentConnections(t *testing.T) {
	ResetRefreshSlots()
	t.Cleanup(ResetRefreshSlots)

	release := make(chan struct{})
	started := make(chan struct{})
	done := make(chan struct{})

	go func() {
		_ = WithRefreshLock("conn-a", func() error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	go func() {
		_ = WithRefreshLock("conn-b", func() error { return nil })
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("connection b blocked on connection a's refresh lock")
	}
	close(release)
}

func TestWithRefreshLock_NoConnectionRunsUnlocked(t *testing.T) {
	ran := false
	if err := WithRefreshLock("", func() error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("WithRefreshLock: %v", err)
	}
	if !ran {
		t.Fatal("fn did not run for an empty connection id")
	}
}

func TestWithRefreshLock_PropagatesError(t *testing.T) {
	ResetRefreshSlots()
	t.Cleanup(ResetRefreshSlots)

	want := errors.New("refresh failed")
	if err := WithRefreshLock("conn-err", func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestRefreshOutcomeMemo_RoundTripAndReset(t *testing.T) {
	ResetRefreshSlots()
	t.Cleanup(ResetRefreshSlots)

	if _, ok := RecentRefreshOutcome("conn-memo"); ok {
		t.Fatal("empty memo returned an outcome")
	}
	RememberRefreshOutcome("conn-memo", RefreshOutcome{Token: "fresh", ProjectID: "pid"})
	out, ok := RecentRefreshOutcome("conn-memo")
	if !ok || out.Token != "fresh" || out.ProjectID != "pid" {
		t.Fatalf("memo = %+v, ok=%v, want fresh/pid", out, ok)
	}
	ResetRefreshSlots()
	if _, ok := RecentRefreshOutcome("conn-memo"); ok {
		t.Fatal("reset did not clear the memo")
	}
}
