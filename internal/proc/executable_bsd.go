//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package proc

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// Darwin and the BSDs expose the image path as a per-pid sysctl. There is no
// /proc/<pid>/exe here, and QueryFullProcessImageName is Windows-only, so this
// is the platform's own answer to the same question.
//
// macOS 26 (Darwin 25) no longer publishes `kern.proc.pathname.<pid>`: the OID
// is gone, not restricted, so the sysctl answers ENOTSUP for every pid and this
// function used to fail for the whole platform. The daemon's pid-file check
// then read every live gateway as "unverifiable", reported it as stopped and
// deleted its claim — which left `stop` with nothing to act on. `ps` reads the
// same fact through libproc, so it is the fallback: the executed image is the
// first field of the process command line, requested with `-ww` so a long path
// is not truncated at the default column width.
func executablePath(pid int) (string, error) {
	// The value is a NUL-terminated char array, so a raw string can carry a
	// trailing NUL that never compares equal to SelfExecutable's.
	buf, err := syscall.Sysctl("kern.proc.pathname." + strconv.Itoa(pid))
	if err == nil {
		if path := trimNUL(buf); path != "" {
			return path, nil
		}
	}
	path, psErr := psImagePath(pid)
	if psErr == nil && path != "" {
		return path, nil
	}
	if err != nil {
		return "", fmt.Errorf("sysctl kern.proc.pathname.%d: %w", pid, err)
	}
	return "", psErr
}

// psImagePath reads the image path from `ps`. Only the first field is taken, so
// an image path that itself contains a space is truncated by this fallback; the
// daemon's claim check treats that as a mismatch and then verifies the recorded
// path against the full command line, where the space is preserved.
func psImagePath(pid int) (string, error) {
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		return "", fmt.Errorf("proc: no image path available for pid %d", pid)
	}
	if field := strings.Fields(line); len(field) > 0 {
		// Executable's contract is a path that compares equal to
		// SelfExecutable, which resolves symlinks; `/var` is a symlink to
		// `/private/var` on macOS and `ps` reports whichever was exec'd.
		return resolveImagePath(field[0]), nil
	}
	return "", fmt.Errorf("proc: no image path available for pid %d", pid)
}

func trimNUL(s string) string {
	for i := range len(s) {
		if s[i] == 0 {
			return s[:i]
		}
	}
	return s
}
