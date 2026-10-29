package handlers

import (
	"time"

	"9router/proxy/internal/db"
)

// usageLocation resolves the zone the usage windows and labels follow.
//
// An unset setting means the server's local zone, which is what the dashboard
// always used before this setting existed; "UTC" or "Asia/Jakarta" pins it
// explicitly. A value that does not parse falls back to UTC rather than to the
// host zone: a typo must not silently depend on where the process runs.
func usageLocation(repo *db.Repo) *time.Location {
	if repo == nil {
		return time.Local
	}
	s, err := repo.GetSettings()
	if err != nil || s == nil || s.Timezone == "" {
		return time.Local
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}
