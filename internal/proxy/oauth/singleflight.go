package oauth

import (
	"sync"
	"time"
)

// Per-connection refresh serialisation.
//
// WHY THIS EXISTS
// Refresh tokens are single-use at most providers: once a refresh token is
// exchanged, the old one is invalidated. If two goroutines refresh the SAME
// connection concurrently — a chat request and a "Test Connection" click
// landing in the same second — both send the same refresh token, the loser gets
// `refresh_token_reused` / `invalid_grant`, and a healthy account is parked as
// reauth_required until the operator signs in again. That is the difference
// between a probe that reports a stale token and a probe that logs the account
// out.
//
// DedupRefresh already collapses callers that arrive with the same refresh
// token. It cannot see the dashboard probe, which refreshes through a different
// path, and it cannot see a caller holding a token that was already rotated.
// This slot keys on the connection id instead, so every path that can exchange
// that connection's credential takes the same lock.
//
// The slot is per connection, not global: refreshing account A never blocks
// account B.
type RefreshSlot struct {
	Mu sync.Mutex
}

var (
	refreshSlotsMu sync.Mutex
	refreshSlots   = map[string]*RefreshSlot{}
)

// SlotFor returns the refresh slot for a connection. The map holds one small
// struct per connection id and is never pruned; the key space is bounded by the
// number of connections an operator actually has (dozens), so the cost is
// negligible.
func SlotFor(connectionID string) *RefreshSlot {
	refreshSlotsMu.Lock()
	defer refreshSlotsMu.Unlock()
	slot, ok := refreshSlots[connectionID]
	if !ok {
		slot = &RefreshSlot{}
		refreshSlots[connectionID] = slot
	}
	return slot
}

// WithRefreshLock runs fn while holding the per-connection refresh lock.
//
// Unlike singleflight.Group, this does not collapse concurrent callers into
// one: every caller runs its own fn body. Only the exchange is serialised,
// which is what lets each caller keep its own credential when no refresh turns
// out to be needed.
func WithRefreshLock(connectionID string, fn func() error) error {
	if connectionID == "" {
		// Nothing to key on: a caller without a connection id is already
		// outside the shared-credential path, so run unlocked rather than
		// serialising every such call on one empty-string key.
		return fn()
	}
	slot := SlotFor(connectionID)
	slot.Mu.Lock()
	defer slot.Mu.Unlock()
	return fn()
}

// RefreshOutcome is the result of one refresh wave for a connection: the fresh
// token on success, or the error that stopped it.
type RefreshOutcome struct {
	Token     string
	ProjectID string
	Err       error
	at        time.Time
}

// refreshOutcomeTTL bounds how long a completed wave is handed to callers that
// queued behind it. It matches the refresh-result cache in dedup.go: long
// enough to absorb a burst (a chat request beside a dashboard probe), short
// enough that a later expiry triggers a real exchange instead of replaying the
// previous token forever.
const refreshOutcomeTTL = 10 * time.Second

var (
	refreshOutcomesMu sync.Mutex
	refreshOutcomes   = map[string]RefreshOutcome{}
)

// RecentRefreshOutcome returns the outcome of a refresh wave that completed
// within the last refreshOutcomeTTL. Callers must hold the per-connection lock
// so the answer cannot be invalidated by a concurrent writer.
func RecentRefreshOutcome(connectionID string) (RefreshOutcome, bool) {
	if connectionID == "" {
		return RefreshOutcome{}, false
	}
	refreshOutcomesMu.Lock()
	defer refreshOutcomesMu.Unlock()
	out, ok := refreshOutcomes[connectionID]
	if !ok {
		return RefreshOutcome{}, false
	}
	if time.Since(out.at) > refreshOutcomeTTL {
		delete(refreshOutcomes, connectionID)
		return RefreshOutcome{}, false
	}
	return out, true
}

// RememberRefreshOutcome records the wave that just finished, so queued callers
// adopt its result instead of exchanging the same single-use refresh token a
// second time.
func RememberRefreshOutcome(connectionID string, out RefreshOutcome) {
	if connectionID == "" {
		return
	}
	out.at = time.Now()
	refreshOutcomesMu.Lock()
	defer refreshOutcomesMu.Unlock()
	refreshOutcomes[connectionID] = out
}

// ResetRefreshSlots clears the per-connection slots. Test-only.
func ResetRefreshSlots() {
	refreshSlotsMu.Lock()
	defer refreshSlotsMu.Unlock()
	refreshSlots = make(map[string]*RefreshSlot)

	refreshOutcomesMu.Lock()
	defer refreshOutcomesMu.Unlock()
	refreshOutcomes = make(map[string]RefreshOutcome)
}
