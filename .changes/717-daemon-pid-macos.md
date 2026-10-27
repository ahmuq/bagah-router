### Daemon control works again on macOS 26 (`status`/`stop` found nothing)

macOS 26 (Darwin 25) no longer publishes the `kern.proc.pathname.<pid>` sysctl.
`proc.Executable` answers with an error there for every PID, so the daemon's
pid-file check (`claim.owner`) could never verify a live gateway: `9router-go
status` reported "not running" for a gateway that was serving, and — worse —
`RunningPID` deleted the claim it could not verify, which left `stop` with no PID
to act on. The gateway could only be killed by hand.

- `proc.Executable` now falls back to `ps -ww -p <pid> -o command=` on
  darwin/BSD, taking the executed image from the first field and resolving
  symlinks so it still compares equal to `SelfExecutable` (`/var` →
  `/private/var` on macOS).
- `claim.owner` asks `proc.ImageMatchesCommandLine` before declaring a mismatch,
  which covers the one case the `ps` fallback cannot represent: an image path
  that contains a space is cut at that space, while the full command line still
  starts with the recorded path.
- Two `internal/browserlogin` tests planted a Wayland socket and asserted the
  Linux-only discovery path on every platform; they now skip unless
  `GOOS=linux` instead of failing on darwin for code that cannot run there.

Verification on the machine that hit it (Darwin 25.6, arm64): `go test ./...`
passes end to end, and the daemon round trip now reports itself —
`./9router-go start` → pid file `46528 /…/9router-go` → `status` "running (pid
46528)" → `stop` "stopped" → `start` again serves `GET /` 200. Before the fix the
same sequence ended with an untracked process and a deleted pid file.
