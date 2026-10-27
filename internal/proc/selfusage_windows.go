//go:build windows

package proc

import "errors"

// SelfUsage has no portable equivalent on Windows in this build: the dashboard
// shows the tile as unavailable rather than inventing a number.
func SelfUsage() (rssBytes int64, cpuPercent float64, err error) {
	return 0, 0, errors.New("proc.SelfUsage: not supported on windows")
}
