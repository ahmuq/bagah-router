### CI fixes and the payload-capture fallback bug

**Frontend test (icon map).** `SettingsView` used `Icon name="monitor"`, which the icon map never
defined — the coverage test fails on any unmapped name by design. The map gained `monitor →
Monitor`, so the Settings icon renders instead of a neutral circle.

**golangci-lint (noctx, gofmt).** The windowed-quota helpers used `db.Exec`/`db.QueryRow`; they now
use `ExecContext`/`QueryRowContext` with the package's established background-context convention,
and the window-quota test is gofmt-clean. `golangci-lint v2.15.0 --new-from-rev` reports 0 issues.

**Stale usage tests.** `TestFailedRequestIsNotCountedAsSpend`, `TestProxyFailClosed_RecordsDiagnosticWithoutUsage`
and `TestComboFallsBackOnZeroContentResponse` still asserted the pre-ledger contract ("a failure
writes no usageHistory row"). Commit `0fdf9584` deliberately changed that — failed requests are
recorded so the status chips and request total see them — but the tests were never updated, which
is why CI has been red. They now pin the actual contract: the failure row exists, is `status:
error`, carries **zero tokens** (never billed; quota and cost read token sums), and the served turn
is the only row with spend. The integration suite and the chat package both pass, including under
`-race`.

**Payload capture: the client-response fallback was dropped.** `Build` only merged the handler's
assembled response text into the holder's client stage when that stage already existed. For lanes
that fill the bounded `ResponseBuf` but never write a client stage (most provider-specific
executors), the Client Response panel came up empty even with capture on. The fallback now fills
the surface when absent and still replaces smaller heads. A new regression test
(`TestCaptureSettingsDriveFrames`) walks the whole chain — settings keys → holder → frame →
reference row → read-back — because every link is silent when broken: capture off and capture
broken both render four empty panels.

**Drawer labeling.** The raw-JSON block at the bottom is the stored metadata row, not the captured
bodies — it is now titled "Request detail · metadata row — bodies are in Captured payloads" so the
copy-json button is not mistaken for the capture. Frames exist only for requests that arrived while
capture was on; older rows legitimately show "No payload frame".

Verified: `make test-integration` green (both packages), `go test -race` green (chat,
payloadcapture, db), `bun run build`, `vet-svelte` 69/69, `bun test` 646, oxlint clean,
`golangci-lint v2.15.0 --new-from-rev` 0 issues, gofmt clean.
