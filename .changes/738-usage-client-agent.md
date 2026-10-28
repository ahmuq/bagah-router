### Usage requests show the client agent, not just the address

The requests table's API Key cell carried the key, the provider account and the client IP — the
caller's agent itself was nowhere, although the reference's row is key → **client label** → address
(`usageClientLabel`: client name, else User-Agent, else "Provider test").

- The chat writers now persist the caller's User-Agent into the detail row (`clientUserAgent`,
  same value the share stats already record).
- The paged list carries it (`json_extract(data,'$.clientUserAgent')`), so the table renders
  `203.0.113.xxx · codex` on the address line — a short product label (codex, claude, opencode,
  kilo, cursor, droid, gemini, goose, cline, windsurf, roo, probe) with the full UA in the tooltip.
- The request drawer's "Client request in" node gained the agent line, with "agent unknown" when a
  row predates UA recording instead of silently omitting it.
- Rows written before this change have no UA and simply render without the suffix.

Verified: new DB test (`TestRequestDetailListCarriesClientUserAgent`), full `go test ./...` (including
the web embed tests after rebuilding `dist`), `bun run build`, `vet-svelte` 69/69, `bun test` 646,
oxlint clean.
