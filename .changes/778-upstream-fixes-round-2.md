### A Claude Code client keeps its own tool names

The OAuth cloak renames every client tool to `<name>_ide` and declares the plain
name as an unusable decoy, so a non-Claude-Code client looks like Claude Code
upstream. When the client *is* Claude Code its tools already carry exactly those
decoy names: the rename left the system prompt instructing "use TaskUpdate" while
the only tool by that name was the dead decoy, and the call came back as
`[Tool TaskUpdate is unavailable]`. The cloak now stands down when the client
declares three or more of Claude Code's own tool names, and skips a decoy whose
name the client already declares.

The test that shipped with this fix pins a CLI-version adoption feature this fork
does not carry, so only the production change is taken.

### Streaming relay: fewer allocations per event

A single-line SSE event no longer goes through `bytes.Join` of one, and both
usage paths skip their unmarshal on a chunk without the JSON `"usage"` key —
which is nearly every chunk of a stream. Measured on this box over a 500-event
stream: `ScanStream` 3 allocs/op at 65608 B/op; the guarded usage capture 42
allocs/op. The handler-side guard wraps the parser this fork has; the Claude
stream accumulator it also guards upstream is a feature not present here.

### Combo health checks stop scanning the pool

`IsProviderAvailable` answered from 1 + N queries and N full-blob unmarshals on
an N-connection pool, and the combo loop re-fetched a lock blob it already held
in memory — twice per rotation pass. The check is now one statement over the
provider's active rows with the model lock parsed in Go under the same fail-open
rules (a malformed lock stays unlocked, where `json_extract` would have errored),
and `db.ConnectionModelLockedData` answers in-memory lock reads. Upstream
measured 8-connection pool health at 77µs/225 allocs → 16µs/28 allocs; the same
shape applies here.

### Translator: a model no longer receives its own argumentless tool call

A turn whose assistant message carried a tool call with no arguments was
converted back into the request as a call the model had just made, so the next
turn repeated it instead of answering. The conversion drops a call it cannot
attribute to a result.

### Claude blocks lose a `caller` they never defined

A `caller` field was written onto content blocks whose schema has no such field;
the API rejects the block rather than ignoring it. It is now dropped from those
blocks.

### Not ported, with the reason

- `#1152` (DeepSeek `reasoning_content`) builds on the byte-stable render fields
  (`resultRaw`/`raw`) that arrived with a later DeepSeek-Web commit; taking it
  alone leaves the conversion referring to fields the struct does not have.
- `#1179` (DeepSeek-Web schema cache bound) lives in
  `executor/deepseek_web_toolbinding.go`, which this fork does not have — its
  lane compiles schemas through a different path with no `jsonschema` dependency.
- `#1199` (Codex quota-exhausted rotation) conflicts with three structural
  features this fork lacks together: the seat attempt budget, the combo
  response-timeout gate and the affinity-eligible rotation strategy.
- `#1171` (allow private/LAN upstreams by default) is a security default, not a
  bug fix, and this fork's SSRF guard is deliberately strict.
