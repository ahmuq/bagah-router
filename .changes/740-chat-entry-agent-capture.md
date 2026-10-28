### Fix: the chat-completions entry never recorded the client agent

The usage table had the agent plumbing (row field, list projection, cell rendering, drawer node) but
every `/v1/chat/completions` row stored `clientUserAgent: ""`. `HandleChatCompletions` builds its
context from `r.Context()` rather than the `h.beginCapture(r.Context(), …)` shape the previous
wiring patched, so only the messages/responses handlers ever set the value. Live check after the
fix: a request with `User-Agent: codex-cli/9.9.9` stores that string, and the list serves it back.

Rows written before this fix stay empty and render without an agent suffix (the drawer says "agent
unknown"); new requests show it under the key as `IP · codex`.

Verified: live capture through the real gateway (`clientUserAgent: "codex-cli/9.9.9"` in
`/api/usage/request-details`), full `go test ./...`, `golangci-lint v2.15.0 --new-from-rev`
0 issues.
