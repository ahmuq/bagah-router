package db

import "testing"

// TestGetSettings_UptimeKuma proves the heartbeat settings survive the stored
// JSON: the push URL, the master switch and the interval are read, while an
// absent block leaves the monitor disabled.
func TestGetSettings_UptimeKuma(t *testing.T) {
	tests := []struct {
		name      string
		settings  string
		wantOn    bool
		wantURL   string
		wantEvery int
	}{
		{
			name:      "configured",
			settings:  `{"uptimeKumaEnabled":true,"uptimeKumaPushUrl":"https://kuma.example.com/api/push/abc","uptimeKumaInterval":120}`,
			wantOn:    true,
			wantURL:   "https://kuma.example.com/api/push/abc",
			wantEvery: 120,
		},
		{
			name:     "absent block stays off",
			settings: `{"rtkEnabled":true}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database, cleanup := setupTestDB(t)
			defer cleanup()
			if _, err := database.Exec(`CREATE TABLE IF NOT EXISTS settings (
				id INTEGER PRIMARY KEY,
				data TEXT NOT NULL
			);`); err != nil {
				t.Fatalf("create settings table: %v", err)
			}
			if _, err := database.Exec(`INSERT INTO settings (id, data) VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET data = excluded.data`, tt.settings); err != nil {
				t.Fatalf("insert settings: %v", err)
			}
			s, err := NewRepo(database).GetSettings()
			if err != nil {
				t.Fatalf("GetSettings: %v", err)
			}
			if s.UptimeKumaEnabled != tt.wantOn {
				t.Errorf("UptimeKumaEnabled = %v, want %v", s.UptimeKumaEnabled, tt.wantOn)
			}
			if s.UptimeKumaPushURL != tt.wantURL {
				t.Errorf("UptimeKumaPushURL = %q, want %q", s.UptimeKumaPushURL, tt.wantURL)
			}
			if s.UptimeKumaInterval != tt.wantEvery {
				t.Errorf("UptimeKumaInterval = %d, want %d", s.UptimeKumaInterval, tt.wantEvery)
			}
		})
	}
}
