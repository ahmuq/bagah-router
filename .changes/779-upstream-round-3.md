### Upstream fixes: stream sentinel, Responses terminal, combo seat limits

Seven fixes from upstream `v1.9.17-exp.6`, applied to this fork's own shape where
upstream had already moved the surrounding code.

- **A Responses turn-end event is terminal.** `response.completed`,
  `response.done` and `response.incomplete` carry no `stop_reason` or
  `finish_reason`, so the SSE copier did not recognise the end of the turn and
  appended a fabricated `network_error` frame after a turn that had succeeded.
  The client saw a working answer followed by an error.
- **One `[DONE]` sentinel per stream.** An upstream sentinel can arrive as CRLF,
  unterminated, or without the space after `data:`, and the copier forwarded
  whatever bytes it got while `finish()` then appended its own `[DONE]`. The
  frame written is now the canonical `data: [DONE]` and `hasDone` makes the tail
  skip it, so a client never sees two sentinels or a malformed one.
- **A combo seat strips the thinking suffix before the capability lookup.** A
  seat recorded as `model(max)` looked up capabilities under the suffixed id,
  missed the table row keyed by the bare model, and published the floor
  capability — `330000/128000` came out as the generic defaults. The strip reuses
  the splitter `internal/providers` already had rather than importing upstream's
  `internal/thinking`, which this fork does not carry.
- **A user-supplied searxng base URL goes through the public-host guard.** The
  search lane concatenated the stored base URL onto the provider endpoint, so a
  private or loopback address was dialled without the SSRF check the rest of the
  media path uses. It is now resolved by `resolveSearchURL`, which refuses a
  private host. The Keenable-only body rewrite from the same commit is left out:
  that provider lane does not exist here.
- **The account editor lists the provider's own models.** It offered only the
  built-in catalogue, so a model added by hand on the provider page could never
  be granted to a Codex account. The list is now the union of catalogue, custom
  models and whatever is already saved on the account, and the allowlist is only
  sent when it changed. Upstream's commit touched script only because its markup
  already existed; here both the picker markup and the `providerSpecificData`
  payload field are written, and the backend already merges that field.
- **Dashboard and login routes stay out of the service worker.** The worker
  intercepted `/login` and `/dashboard`, so a navigation could be answered from
  the cached shell instead of reaching the gateway.
- Also carried from the previous round: a Claude Code client keeps its own tool
  names, `caller` is dropped from blocks that do not define it, a model no longer
  receives its own argumentless tool call, and two allocation/query reductions on
  the streaming and combo paths.

Not ported:

- `#1250`, `#1152`, `#1234`, `#1246` and the antigravity roster work all build on
  `internal/thinking` or on the antigravity roster cache, neither of which exists
  here.
- `#1249` (media dialled-address) needs the antigravity 404 table from the same
  lane.
- `#1170`/`#1179` (DeepSeek-Web byte-stable renders, schema cache bound) live in
  `deepseek_web_toolbinding.go`, a file this fork does not have.

Verified: `go test ./...`, `go test ./internal/integration -tags=integration`,
`bun test src`, `bun run ratchet:svelte`, `bun run build`, `make build`.
