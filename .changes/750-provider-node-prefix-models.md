### Custom provider nodes publish under their prefix, never their storage id

Adding a custom provider created models like
`openai-compatible-chat-sako/bansos/deepseek-v4.1-flash` in `/v1/models` — the
node's *storage* id in front of every model, on a provider the operator had
already named `sako`. Two independent causes, both fixed:

- **The publish path never read the node's prefix.** The dashboard writes the
  display prefix to `providerNodes.data.prefix`, while a connection created
  from that node stores only its credential. `appendConnectionModels` looked at
  the connection (top-level `prefix`, then `providerSpecificData.prefix`) and
  fell back to the storage alias, so a node published correctly only when its
  connection happened to carry a duplicate of the prefix. The node's prefix is
  now the third source: connection override → node prefix → storage alias.
- **Deleted nodes left their models behind.** `?all=1` published custom rows
  keyed by a node id whose node no longer existed — unroutable (resolution needs
  the node row for its base URL and credential) and spelled with the storage id.
  Those rows are now skipped; the table is untouched, so re-creating a node
  brings its models back.

`/v1/models`, `?all=1` and `?mode=connected` now agree: no
`openai-compatible-*`, `anthropic-compatible-*` or `custom-embedding-*` prefix
survives in any listing (measured on a live install: 0 leaks in all three, where
`?all=1` previously carried 243).

The disabled-model gate keeps working under the new spelling — it already
checked both the storage alias and the node prefix, which is why hiding a model
never depended on this bug being present.

Verified: three new table tests (node prefix without a connection prefix, orphan
exclusion, live node still publishing under its prefix), the existing
compatible-node gate test updated from the buggy expectation to `sako/keep-me`,
`go test ./...` and `bun test src` green, and the live gateway re-queried after
`make build`.

**Dashboard surfaces follow the same rule.** `GET /api/usage/providers` labelled
a custom node by its storage id — the usage filter offered
`openai-compatible-chat-sako` as a provider name — and `GET /api/models/meta`
published latency and custom-row entries under that id as well as the prefix, so
the combo editor carried both spellings for every node model. Both now use the
node's registered prefix; a stale entry for a deleted node is dropped. The
connection and custom-model endpoints still carry the storage id, because that
is the key a write addresses — the dashboard already renders it through the
node's name (`providerDisplayName`), which is why the provider page shows
"Sako" and `sako/bansos/…` and no storage id at all.

Verified live: `/api/usage/providers` names `ahmuq`, `sako`, `bd`;
`/api/models/meta` has 0 storage-id keys (243 before); the provider detail page
for a custom node shows `sako/bansos/deepseek-v4.1-flash` with no
`openai-compatible-*` string anywhere in its text.
