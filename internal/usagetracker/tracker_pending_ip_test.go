package usagetracker

import "testing"

// TestTrackPendingCountsUniqueIPs pins the in-flight pill's numbers: Count is
// the total requests in flight, Ips the distinct addresses they come from, and
// an address disappears as soon as its last request finishes — the map is a
// live gauge, never a history of client addresses.
func TestTrackPendingCountsUniqueIPs(t *testing.T) {
	tr := NewTracker()

	tr.TrackPendingRequested("combo", "", "m1", "p", "c1", true, false, "203.0.113.7")
	tr.TrackPendingRequested("combo", "", "m1", "p", "c1", true, false, "203.0.113.7")
	tr.TrackPendingRequested("combo", "", "m2", "p", "c2", true, false, "198.51.100.9")

	state := tr.GetActiveState(nil).Pending
	if state.Count != 3 {
		t.Fatalf("count = %d, want 3", state.Count)
	}
	if len(state.Ips) != 2 {
		t.Fatalf("ips = %v, want two distinct addresses", state.Ips)
	}
	if state.Ips[0] != "198.51.100.9" || state.Ips[1] != "203.0.113.7" {
		t.Errorf("ips = %v, want sorted distinct addresses", state.Ips)
	}

	t.Run("finishing one request of two from an address keeps it listed", func(t *testing.T) {
		tr.TrackPendingRequested("combo", "", "m1", "p", "c1", false, false, "203.0.113.7")
		state := tr.GetActiveState(nil).Pending
		if state.Count != 2 || len(state.Ips) != 2 {
			t.Fatalf("count=%d ips=%v, want 2 requests from 2 addresses", state.Count, state.Ips)
		}
	})

	t.Run("finishing the last request drops the address", func(t *testing.T) {
		tr.TrackPendingRequested("combo", "", "m1", "p", "c1", false, false, "203.0.113.7")
		tr.TrackPendingRequested("combo", "", "m2", "p", "c2", false, true, "198.51.100.9")
		state := tr.GetActiveState(nil).Pending
		if state.Count != 0 || len(state.Ips) != 0 {
			t.Fatalf("count=%d ips=%v, want an idle gauge", state.Count, state.Ips)
		}
	})
}
