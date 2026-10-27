package payloadcapture

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Config is the resolved capture decision for one request. It is read once at
// request start and pinned on the holder, so a mid-stream settings change
// cannot split one request's stages across two policies.
type Config struct {
	Mode      Mode
	Depth     Depth
	Retention time.Duration
}

// Enabled reports whether a decision stores anything at all: the none mode is
// the fail-closed default, and an unknown stored string parses to it.
func (c Config) Enabled() bool { return c.Mode == ModeFull || c.Mode == ModeMetadata }

// Defaults is what a missing or failed settings read means: capture off,
// minimum depth, default window. A failed read must not turn into capture
// (fail closed), which is why this answer is the safest one.
func Defaults() Config {
	return Config{Mode: ModeNone, Depth: DepthMinimum, Retention: DefaultRetention}
}

var (
	defaultMu    sync.Mutex
	defaultStore *Store
)

// SetDefault installs the process store. Boot calls it once; tests install
// their own temp-dir store the same way. The assignment always replaces: a
// second boot in one process is not a supported state, and tests need a fresh
// store per fixture — a once-only setter silently kept the first test's
// directory and wrote frames under a deleted temp dir.
func SetDefault(s *Store) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultStore = s
}

// Get returns the process store, or nil when boot never installed one —
// capture is additive, and a nil store means every capture call no-ops
// through the nil checks rather than panicking.
func Get() *Store {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	return defaultStore
}

// ResolveDirectory picks the frame directory: PAYLOAD_CAPTURE_DIR override,
// else <data dir>/payloads beside the SQLite root. The db dir is chmod 0700,
// and frames can carry prompt text, so the payloads dir follows the same
// policy it is nested under.
func ResolveDirectory(dataDir string) string {
	if override := os.Getenv("PAYLOAD_CAPTURE_DIR"); override != "" {
		return override
	}
	return filepath.Join(dataDir, "payloads")
}
