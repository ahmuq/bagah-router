//go:build !windows

package proc

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// SelfUsage reports this process's resident set size and CPU percentage.
//
// `ps` answers both on every Unix without cgo, and the caller polls it at a
// dashboard cadence (seconds), so one short-lived process per read is cheaper
// than a platform-specific reader with its own build tags — and it is the same
// source the operator would check by hand.
func SelfUsage() (rssBytes int64, cpuPercent float64, err error) {
	out, err := exec.Command("ps", "-p", strconv.Itoa(os.Getpid()), "-o", "rss=,%cpu=").Output()
	if err != nil {
		return 0, 0, fmt.Errorf("proc.SelfUsage: ps: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 {
		return 0, 0, fmt.Errorf("proc.SelfUsage: unexpected ps output %q", strings.TrimSpace(string(out)))
	}
	// ps reports RSS in KiB.
	kb, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("proc.SelfUsage: parse rss: %w", err)
	}
	cpu, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return 0, 0, fmt.Errorf("proc.SelfUsage: parse cpu: %w", err)
	}
	return kb * 1024, cpu, nil
}
