package providers

import (
	"testing"
	"time"
)

// TestOAuthConnectionDataIsExpired pins the empty-expiry semantics: a token
// with no recorded expiry is usable, not stale. Treating it as expired forces a
// refresh on every request, and a grant without a refresh token then fails the
// request and gets parked as reauth_required — the "Claude logs itself out"
// symptom.
func TestOAuthConnectionDataIsExpired(t *testing.T) {
	tests := []struct {
		name      string
		expiresAt string
		want      bool
	}{
		{name: "absent expiry is not expired", expiresAt: "", want: false},
		{name: "future expiry is not expired", expiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), want: false},
		{name: "expiry inside the 60s lead is expired", expiresAt: time.Now().Add(30 * time.Second).UTC().Format(time.RFC3339), want: true},
		{name: "past expiry is expired", expiresAt: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), want: true},
		{name: "unparseable expiry is expired", expiresAt: "not-a-timestamp", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := &OAuthConnectionData{ExpiresAt: tt.expiresAt}
			if got := conn.IsExpired(); got != tt.want {
				t.Fatalf("IsExpired() = %v, want %v (expiresAt=%q)", got, tt.want, tt.expiresAt)
			}
		})
	}
}
