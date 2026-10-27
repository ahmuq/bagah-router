### Share page stats: public model names, reference IP mask, agent badges

The "Stats & activity" section exposed what the prefix exists to hide and said nothing about who
called.

- **Models are publicized.** The ledger records the real model id
  (`river/deepseek-ai/DeepSeek-V4.1-Flash-1017`); the share page now folds that through the alias
  chain and renders the link's public name — `bansos/DeepSeek-V4.1-Flash-1017` — merging rows that
  collapse to the same public id. No prefix, no change.
- **Addresses mask like the reference** (`maskClientIp`): IPv4 `203.0.113.xxx`, IPv4-mapped IPv6
  keeps its prefix with the embedded tail masked, IPv6 keeps four hextets (`2001:db8:1:2:xxxx`),
  garbage answers `***` instead of an empty cell.
- **Agent column.** The usage writer now records the caller's `User-Agent` in the ledger's meta
  (bounded to 256 chars), and the stats fold renders the reference's Client badge: a short product
  token when the UA names one this gateway knows (codex, claude, opencode, kilo, cursor, droid,
  gemini, goose, cline, windsurf, roo), else the leading product word, else `unknown`. Rows written
  before this change have no UA and honestly read `unknown`.
- The models table gained the reference's rank column; the address table gained the Client column.

Verified: updated stats-endpoint test (prefixed public model name, `a.b.c.xxx` mask, `codex` badge)
and new unit tests for the mask and the agent normalizer; full `go test ./...`,
`golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte` 69/69,
`bun test` 646, oxlint clean. Live: the link's stats now render
`bansos/DeepSeek-V4.1-Flash-1017`, `127.0.0.xxx`, agent `unknown` for pre-change traffic.
