### Upstream sync: hostname egress proxies, usage rollup before prune, Antigravity resilience

Three upstream fixes that apply to code this fork already carries, chosen
because each one fails silently rather than loudly.

- **A hostname-named egress proxy is exempt from the SSRF guard by
  resolution** (upstream `e7299f01`, #1079). The dial guard compares the
  *resolved* `ip:port`, but the allowlist only ever remembered the strings the
  operator typed, so `connectionProxyUrl: http://hatch-egress-proxy:3128`
  resolving inside `198.18.0.0/15` was refused on every request with
  `request to private/reserved IP blocked by SSRF protection` — and under
  `strictProxy` there was no fallback. The allowlist now resolves remembered
  proxy names and compares addresses, cached behind `singleflight` (5 min for
  answers, 30 s for failures) so the hot dial path pays no lookup, and the
  lookup runs under `context.WithoutCancel` — a singleflight flight inherits
  its first caller's context, so one hung-up request used to cancel the lookup
  for every concurrent waiter and cache the cancellation as a failure. The
  exemption is the proxy endpoint itself, never its reserved range: a dial to
  any other address in that range is still blocked.
- **Usage is rolled up before retention deletes it** (upstream `99678843`,
  #1059). `PruneUsageHistory` deleted raw rows without folding them into
  `usageDaily`, so every analytics window older than `usageHistoryRetentionDays`
  lost its per-day, per-provider, per-model history permanently.
  `RollupUsageHistoryBeforeDate` now aggregates the rows being purged and
  merges them into the daily summaries in the same pass. Days that already have
  a live `usageDaily` entry are skipped — the request path writes those in real
  time, so folding them again would double-count tokens and requests.
- **Antigravity: per-connection admission, backoff, breaker** (upstream
  `59178c46`, #1008) and **TOS bans surface their appeal link** (upstream
  `e4b71af1` + `87488ca2`, #996/#1016). The new `internal/connlimit` caps
  in-flight requests per connection (3) on the native Gemini lane, which
  `gemini-cli` shares, and widens an exponential jittered backoff
  on repeated 403/429, and opens a circuit breaker after three consecutive
  failures (30 s cool-down, one half-open probe). A `TOS_VIOLATION` 403 bypasses
  both and parks the account for 24 hours instead, because waiting never clears
  it. The probe now recognises Google's ban body, stores the appeal URL in
  `providerSpecificData.verificationUrl`, and redacts every allow-listed appeal
  link out of `lastError` — including for connections saved under the `agy`
  alias, which used to miss the detection entirely.

Port notes: the fork has no `internal/thinking` writer table and no
`translator/openai_filter*`, so the related upstream stream/thinking commits
(`ce62273a`, `1c32395f`, `fc266828`, `45e0c015`) were deliberately not taken;
they would need those layers built first. The deepseek-web envelope fix
(`0fae18fe`), Groq `reasoning_format` pin (`391f25ce`) and Responses
`client_metadata` strip (`6d123a1f`) apply cleanly but target providers this
deployment does not enable, so they are left for a batch that exercises them
rather than landing unverified. The Antigravity cherry-picks needed
manual resolution in three places the fork has diverged: the OAuth refresh
singleflight (the fork's leader already merges the refreshed row, so the
upstream pre-refactor body was rejected and only its `closeAntigravityState`
call was added to the leader path), the provider-delete handler (kept the
fork's audit entry and appended the breaker release), and the error classifier
(the fork had no `LooksLikePermanentFailure` family; the upstream helper set
came with the commit, since the pinned tests depend on it). Upstream's probe
test also passed the connection id where the provider belongs; the call is
fixed to `antigravity` so the assertion actually exercises the ban path.

Verified: `go test ./internal/proxy/...`, `./internal/db/`, `./internal/providers/`,
`./internal/connlimit/`, `./internal/handlers/dashboard/`, `./internal/handlers/chat/`.
