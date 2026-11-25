### agy-acp: seed tool results by name + arguments, not name alone

The MCP bridge that carries client tools into the `agy` subprocess served a
seeded result for ANY re-invocation of a tool whose name had a prior result.
`seedToolResults` keyed the map by tool name only, so on a later turn agy
calling `bash` with a NEW command — or `grep` with a new pattern, or `eval` on
new code — received the previous turn's output instead of a fresh `tool_calls`
delta to the client. The model saw its calls "answered" without anything
executing and concluded the bridge was replaying stale transcript history (the
exact "bridge memutar ulang hasil lama, buka sesi baru" failure an operator
hit on Windows); only a fresh session cleared the stale seeds.

The seed now keys on `SeedKey(name, canonicalized-arguments)`:

- Same name + same arguments → seed served. This is the genuine replay the
  bridge exists to short-circuit (prevents the emit-forever loop the original
  comment guards against), and it is idempotent by construction.
- Same name + different arguments → falls through to `MCPCall`, the client
  executes it, the turn proceeds normally. No new session needed.

Arguments are canonicalized through a JSON round-trip so key order and
whitespace in the model's re-invocation cannot defeat the match. `SeedKey`
lives in the `agy` package and is used by both the executor's history seeding
and the bridge's `tools/call` lookup, so the two can never disagree on a key's
spelling. `TestMCPBridgeNewArgumentsAreForwarded` pins the fix.

Verified: `go build ./...`; `go test ./internal/acp/agy/` (incl. the new
test), `./internal/proxy/executor/` ok.
