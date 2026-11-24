### Restore upstream recovery batch and close the test gaps it exposed

The working tree was left mid-cherry-pick: production files from upstream
`main` were present, but the matching tests, several whole source files and
three helper packages were missing, so `go build ./...` and 39 tests failed.

**Restored from upstream (`luqman-v1/9router-go` @ `d508ba74`):**

- Whole missing files: `internal/db` (PostgreSQL engine, settings parse/writes,
  rebind driver, custom-model extra body), `internal/errclass/`,
  `internal/resilience/`, `internal/promptcache/`, `internal/jsonfence/`,
  `internal/headroom/`, media Cloudflare AI lane, translator `gemini_cli`,
  chat lanes (`session_affinity`, `resilience_admit`, `proxy_pool_walk`,
  `combo_budget`, ...), dashboard cline catalog + usage providers,
  `internal/proxy/relay_transport.go`, executor `github.go`,
  `internal/providers/provider_registry.go` and friends.
- Tests realigned with their production code: `errorclassify_test.go` (400
  credit codes now need the structured code, per `19ca84a6`),
  `live_catalog_test.go` + handler test (Kiro region guard, `7a176720`),
  combo seat limits, oauth lock, proxy connection (relay transport),
  provider node validate/update/suffix/g23b (private networking default,
  `5b56c764`), media cloudflare/embeddings/multimodal, translator DSML +
  response + `claude_usage_terminal_test.go` (deferred terminal pair),
  validate tests (API-key probes carry no identity UA), dialer allowlist.

**Fork features re-applied on top (were clobbered by the partial sync):**

- `resolveAliasChain` + alias-before-split resolution in
  `internal/handlers/chat/resolution.go` (share-page slashed aliases).
- `comboSeatLimits` window modes (`min`/`max`/custom per `db.ComboStrategy`)
  in `internal/handlers/chat/models_list.go`.
- Claude + Anthropic connection model listing branches in
  `internal/handlers/dashboard/connections.go`, plus the
  `IsDiscoverableAntigravityModel` picker filter (`4cf73e4d`).
- Cloudflare image lane dispatch in `internal/handlers/media/media.go`
  (`a03badf6`), Claude 5.5 thinking-off/tool-choice rules in
  `internal/proxy/executor/providers.go` (`c010a4a7`).

**Dependencies (§4.F gate passed: all five `CROSS_TARGETS` build with
`CGO_ENABLED=0`):**

- `github.com/jackc/pgx/v5` added (opt-in PostgreSQL backend, pure Go).
- `gorilla/websocket` → `v1.5.4-0...d67f41855da4`, `x/net` → `v0.62.0`,
  `x/crypto` → `v0.58.1-0...2f1f834330b2` — `govulncheck` now reports
  "Your code is affected by 0 vulnerabilities." (the net/http GO-2026-6859
  hit is the local toolchain, go1.27.4 clears it; CI already pins a fixed
  toolchain).

**Verified:** `go build ./...`; `go test ./...` 71 packages ok;
`go test ./internal/integration/ -tags=integration` ok (~85s);
`web/` has zero changes in this diff.
