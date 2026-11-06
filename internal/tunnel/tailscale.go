package tunnel

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"9router/proxy/internal/config"
	"9router/proxy/internal/log"
)

// Tailscale probes and lifecycle live here rather than in the dashboard handler
// so the watchdog can reach them without importing the handlers package. The
// handler owns the HTTP surface; this owns the questions the binary answers
// about the daemon, and both must agree or the dashboard shows one state while
// the watchdog acts on another.

// ErrTailscaleMissing is returned when no tailscale binary is reachable. It is
// a sentinel so a caller can tell "not installed" apart from "installed but not
// logged in", which need different messages in the dashboard.
var ErrTailscaleMissing = errors.New("Tailscale CLI is not installed or detected on your system path")

// ErrTailscaleNotLoggedIn means the daemon answered but cannot serve a funnel
// until a human authenticates it.
var ErrTailscaleNotLoggedIn = errors.New("Tailscale daemon is not running or logged in. Run 'tailscale up' to log in.")

// ErrFunnelNotEnabled means the operator's tailnet has the Funnel feature
// switched off. No amount of retrying fixes that; the console has to say so
// and point at the admin console.
var ErrFunnelNotEnabled = errors.New("tailscale funnel is not enabled on this tailnet")

// AuthKeyError reports an auth key the daemon refused. The CLI's own output is
// carried because "exit status 1" says nothing about whether the key expired,
// was already consumed, or belongs to another tailnet.
type AuthKeyError struct {
	Detail string
}

func (e *AuthKeyError) Error() string {
	return "Tailscale auth key rejected: " + strings.TrimSpace(e.Detail)
}

// funnelDefaultEnableURL is where an operator turns Funnel on when the CLI does
// not print its own link.
const funnelDefaultEnableURL = "https://login.tailscale.com/admin/settings/features"

// loginURLPattern matches the authentication link tailscaled prints. It is
// compiled once: the interactive enable path runs at most a handful of times
// per process, but a package-level regexp is the boring shape and avoids a
// recompile on every retry.
var loginURLPattern = regexp.MustCompile(`https://login\.tailscale\.com/[^\s]+`)

// fileExists reports whether a path exists and is a regular file. The IsDir
// check matters because a directory named `tailscale` on the PATH would
// otherwise be reported as an installed binary.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

var (
	// tailscaleBinFn and tailscaleExecFn are seams. A watchdog tick that shells
	// out to the operator's real tailscale every 60 seconds is not a health
	// check, it is a background job mutating state nobody asked it to touch.
	tailscaleBinFn  = findTailscaleBin
	tailscaleExecFn = func(ctx context.Context, bin string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, bin, args...).CombinedOutput()
	}
)

// tailscaleCandidatePaths covers the install locations the dashboard already
// knows about.
var tailscaleCandidatePaths = []string{
	"/usr/local/bin/tailscale",
	"/opt/homebrew/bin/tailscale",
	"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	"/usr/sbin/tailscale",
	"/usr/bin/tailscale",
	"/snap/bin/tailscale",
}

func findTailscaleBin() string {
	if p, err := exec.LookPath("tailscale"); err == nil && p != "" {
		return p
	}
	for _, cand := range tailscaleCandidatePaths {
		if fileExists(cand) {
			return cand
		}
	}
	if runtime.GOOS == "windows" {
		for _, cand := range []string{
			`C:\Program Files\Tailscale\tailscale.exe`,
			`C:\Program Files (x86)\Tailscale\tailscale.exe`,
		} {
			if fileExists(cand) {
				return cand
			}
		}
	}
	return ""
}

// hasBrew reports whether Homebrew is available, so the dashboard can offer an
// install command instead of telling a macOS operator to go read the docs.
func hasBrew() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	if _, err := exec.LookPath("brew"); err == nil {
		return true
	}
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"} {
		if fileExists(p) {
			return true
		}
	}
	return false
}

// tailscaleStatusJSON is the subset of `tailscale status --json` these probes
// need. BackendState says whether the daemon is usable, AuthURL carries the
// pending login link, and Self.DNSName is the node's own public name.
type tailscaleStatusJSON struct {
	BackendState string `json:"BackendState"`
	AuthURL      string `json:"AuthURL"`
	Self         struct {
		DNSName string `json:"DNSName"`
		Online  bool   `json:"Online"`
	} `json:"Self"`
}

func probeTailscaleStatus(ctx context.Context, bin string) (*tailscaleStatusJSON, error) {
	if bin == "" {
		return nil, ErrTailscaleMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	out, err := tailscaleExecFn(ctx, bin, "status", "--json")
	if err != nil {
		return nil, err
	}
	var st tailscaleStatusJSON
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// TailscaleCheck is the dashboard's view of the local Tailscale install.
type TailscaleCheck struct {
	Installed     bool
	DaemonRunning bool
	LoggedIn      bool
	TunnelURL     string
	BrewAvailable bool
}

// CheckTailscale probes the binary and its daemon without mutating anything.
func CheckTailscale(ctx context.Context) TailscaleCheck {
	out := TailscaleCheck{BrewAvailable: hasBrew()}
	bin := tailscaleBinFn()
	if bin == "" {
		return out
	}
	out.Installed = true

	st, err := probeTailscaleStatus(ctx, bin)
	if err != nil || st == nil {
		return out
	}
	out.DaemonRunning = true
	out.LoggedIn = st.BackendState == "Running"
	if out.LoggedIn && st.Self.DNSName != "" {
		out.TunnelURL = "https://" + strings.TrimSuffix(st.Self.DNSName, ".")
	}
	return out
}

// TailscaleDaemonUp reports whether the Tailscale daemon is running and logged
// in. A logged-out daemon is reported as down on purpose: a funnel cannot be
// established against it, and the recovery path would otherwise retry forever
// against a node that needs a human to authenticate.
func TailscaleDaemonUp(ctx context.Context) bool {
	bin := tailscaleBinFn()
	if bin == "" {
		return false
	}
	st, err := probeTailscaleStatus(ctx, bin)
	return err == nil && st != nil && st.BackendState == "Running"
}

// TailscaleFunnelUp reports whether the funnel is currently serving. It is
// checked by asking for the funnel's status rather than by probing a URL,
// because the hostname is the operator's and this package must not assume it.
func TailscaleFunnelUp(ctx context.Context) bool {
	bin := tailscaleBinFn()
	if bin == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	out, err := tailscaleExecFn(ctx, bin, "funnel", "status")
	if err != nil {
		return false
	}
	// `funnel status` exits 0 with an empty list when nothing is served, so
	// the output has to be read rather than the exit code trusted.
	return strings.Contains(strings.ToLower(string(out)), "https://")
}

// StartTailscaleFunnel establishes the funnel for port. It mirrors the
// dashboard's enable path: `--bg` so the call returns once the funnel is up
// rather than holding the connection open.
func StartTailscaleFunnel(ctx context.Context, port int) error {
	bin := tailscaleBinFn()
	if bin == "" {
		return ErrTailscaleMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	out, err := tailscaleExecFn(ctx, bin, "funnel", "--bg", strconv.Itoa(port))
	if err != nil {
		return &TailscaleError{Output: string(out), Err: err}
	}
	if strings.Contains(string(out), "Funnel is not enabled") {
		return ErrFunnelNotEnabled
	}
	return nil
}

// TailscaleError carries the CLI's own output, because a bare "exit status 1"
// tells the operator nothing about whether the funnel feature is off, the
// daemon is logged out, or the port is already taken.
type TailscaleError struct {
	Output string
	Err    error
}

func (e *TailscaleError) Error() string {
	if out := strings.TrimSpace(e.Output); out != "" {
		return "tailscale: " + out
	}
	return "tailscale: " + e.Err.Error()
}

func (e *TailscaleError) Unwrap() error { return e.Err }

// TailscaleEnableResult is the outcome of an enable attempt.
//
// NeedsLogin and FunnelNotEnabled are outcomes rather than errors: both need
// the operator to visit a page, and the dashboard renders a button from them.
// Collapsing either into a 400 would turn a flow with a next step into a
// dead end.
type TailscaleEnableResult struct {
	Success          bool
	TunnelURL        string
	NeedsLogin       bool
	AuthURL          string
	FunnelNotEnabled bool
	EnableURL        string
}

// tailscaleLoginWithKey authenticates this node with an auth key.
//
// `--authkey` is passed as an argument rather than through the environment
// because tailscaled reads it from the command line on `up`. The key is not
// logged: it appears in the process table either way, but putting it in the
// console log as well would leave it in a file anyone with log access can read.
func tailscaleLoginWithKey(ctx context.Context, bin, authKey string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	out, err := tailscaleExecFn(ctx, bin, "up", "--authkey="+authKey, "--accept-routes")
	if err != nil {
		return &AuthKeyError{Detail: string(out)}
	}
	// A key that is expired, revoked, or already consumed makes `up` exit
	// non-zero with a message. Confirm the node actually came up rather than
	// trusting the exit code alone.
	st, statusErr := probeTailscaleStatus(ctx, bin)
	if statusErr != nil || st == nil || st.BackendState != "Running" {
		return &AuthKeyError{Detail: "node did not come up after key authentication"}
	}
	return nil
}

// interactiveAuthURL obtains the login link for a daemon that is installed but
// not authenticated. The URL may already be in `status --json`; when it is not,
// `tailscale up --reset` prints it.
func interactiveAuthURL(ctx context.Context, bin string, st *tailscaleStatusJSON) string {
	if st != nil && st.AuthURL != "" {
		return st.AuthURL
	}
	upCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, _ := tailscaleExecFn(upCtx, bin, "up", "--reset")
	return loginURLPattern.FindString(string(out))
}

// EnableTailscale authenticates the node when needed and starts the funnel.
//
// An auth key takes a different path from the interactive login: instead of
// returning a URL for the operator to visit, it authenticates the node
// directly and the enable continues straight to the funnel. That is what makes
// a headless gateway reachable at all.
func EnableTailscale(ctx context.Context, authKey string) (TailscaleEnableResult, error) {
	bin := tailscaleBinFn()
	if bin == "" {
		return TailscaleEnableResult{}, ErrTailscaleMissing
	}

	if strings.TrimSpace(authKey) != "" {
		if err := tailscaleLoginWithKey(ctx, bin, strings.TrimSpace(authKey)); err != nil {
			// A rejected key is reported as such rather than falling through to
			// the browser flow: the operator asked for key auth, and silently
			// opening a login URL instead would leave them waiting on a browser
			// that never appears on a headless machine.
			return TailscaleEnableResult{}, err
		}
	} else {
		st, err := probeTailscaleStatus(ctx, bin)
		if err != nil || st == nil || st.BackendState != "Running" {
			if authURL := interactiveAuthURL(ctx, bin, st); authURL != "" {
				return TailscaleEnableResult{NeedsLogin: true, AuthURL: authURL}, nil
			}
			return TailscaleEnableResult{}, ErrTailscaleNotLoggedIn
		}
	}

	// Reset any existing funnel before starting a fresh one. The reset is
	// best-effort: it fails when no funnel was configured, which is not an
	// error worth stopping the enable for.
	_, _ = tailscaleExecFn(ctx, bin, "funnel", "--bg", "reset")

	port := config.LoadConfig().Port
	if port <= 0 {
		port = 20130
	}

	funnelCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := tailscaleExecFn(funnelCtx, bin, "funnel", "--bg", strconv.Itoa(port))
	outStr := string(out)

	if strings.Contains(outStr, "Funnel is not enabled") {
		enableURL := funnelDefaultEnableURL
		if match := loginURLPattern.FindString(outStr); match != "" {
			enableURL = match
		}
		return TailscaleEnableResult{FunnelNotEnabled: true, EnableURL: enableURL}, nil
	}
	if err != nil && !strings.Contains(outStr, "available at") {
		return TailscaleEnableResult{}, fmt.Errorf("Failed to start Tailscale funnel: %s", strings.TrimSpace(outStr))
	}

	// Retrieve the actual public DNS name from a fresh probe: starting the
	// funnel can change what the node reports, and the auth-key path has no
	// earlier probe at all.
	stFresh, err := probeTailscaleStatus(ctx, bin)
	if err != nil || stFresh == nil || stFresh.Self.DNSName == "" {
		return TailscaleEnableResult{}, errors.New("Tailscale funnel started but failed to retrieve DNS name")
	}
	tunnelURL := "https://" + strings.TrimSuffix(stFresh.Self.DNSName, ".")

	// Record the origin the funnel now dials, so the watchdog can tell a
	// healthy funnel from one left behind by a later port change. A manual
	// enable is as much of an establishment as a watchdog restart.
	svc.setFunnelPort(port)

	log.Info("tunnel", "tailscale funnel enabled", "url", tunnelURL, "port", port)
	return TailscaleEnableResult{Success: true, TunnelURL: tunnelURL}, nil
}

// DisableTailscale resets the background funnel. The daemon itself is left
// running: it is an OS service with its own login state, and stopping it would
// throw that away to solve a problem the operator did not report.
func DisableTailscale(ctx context.Context) error {
	bin := tailscaleBinFn()
	if bin == "" {
		return nil
	}
	if _, err := tailscaleExecFn(ctx, bin, "funnel", "--bg", "reset"); err != nil {
		log.Warn("tunnel", "tailscale funnel reset failed", "error", err)
	}
	svc.setFunnelPort(0)
	return nil
}
