package db

import (
	"testing"
	"time"

	"9router/proxy/internal/models"
)

func TestIsApiKeyBanned(t *testing.T) {
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)

	tests := []struct {
		name          string
		key           *models.APIKey
		wantBanned    bool
		wantUntilText bool
	}{
		{name: "nil key is not banned", key: nil},
		{name: "no reason is not banned", key: &models.APIKey{}},
		{name: "reason without deadline is permanent", key: &models.APIKey{BanReason: "leaked"}, wantBanned: true},
		{name: "future deadline bans", key: &models.APIKey{BanReason: "abuse", BannedUntil: future}, wantBanned: true, wantUntilText: true},
		{name: "past deadline has lapsed", key: &models.APIKey{BanReason: "abuse", BannedUntil: past}},
		{name: "unparseable deadline stays banned", key: &models.APIKey{BanReason: "abuse", BannedUntil: "not-a-date"}, wantBanned: true, wantUntilText: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			banned, until := IsApiKeyBanned(tt.key, time.Now())
			if banned != tt.wantBanned {
				t.Fatalf("banned = %v, want %v", banned, tt.wantBanned)
			}
			if tt.wantUntilText && until == "" {
				t.Error("expected a deadline to be reported")
			}
			if !tt.wantUntilText && until != "" {
				t.Errorf("until = %q, want no deadline", until)
			}
		})
	}
}
