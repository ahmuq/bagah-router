### Self-update channel no longer points at upstream (and is off by default)

Every update surface named `luqman-v1/9router-go`: the compiled-in
`DefaultUpdateURL`/`DefaultGitHubRepo`, `version.json`, both install scripts,
README badges and one-liners, issue templates, the Telegram notifier, sitegen's
default repo, the changelog fetch in `chat.go`, and the dashboard's repository
links. A gateway installed from this fork checked *upstream's* channel for
updates — it would have found upstream's next experimental build, self-updated
away from this fork, and silently discarded every local change.

All surfaces now name `ahmuq/bagah-router`. The repo is private, so its raw
manifest and Releases API answer 404 to the anonymous gateway, and per
operator decision the compiled-in channel is now **empty**: `CheckUpdate`
fails fast with "update channel is not configured" (the existing
unconfigured-channel guard) instead of dialing someone else's release API. A
build that wants checks sets `UPDATE_URL` / `UPDATE_REPO` to a channel it
controls; `version.json` stays in-repo so the manifest format is anchored if a
public mirror appears.

Install scripts keep the fork's owner/name (they are run against a checkout or
a future public release; while the repo is private the raw one-liners 404 for
anonymous callers).

Verification: `go test ./internal/updater/` and `./tools/sitegen/` pass, and a
live gateway answers `GET /api/version/check` with the guard, not a network
call. `grep -rn 'luqman-v1/9router-go'` over runtime code now returns only
historical changelog prose.
