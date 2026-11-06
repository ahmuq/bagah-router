### Stuck-loop detection on the usage ledger

Ported from upstream's `internal/detection` (with its later false-positive fix):
three deterministic rules over the trailing tool calls of a request — the same
tool with identical arguments three or more times in a row, a two- or three-tool
cycle repeated, and a tool that kept returning the same error. Each finding
carries a rule id, a severity, a human sentence, the tool and the count.

Findings are computed where the request is recorded, from the raw request body
parsed into the OpenAI message shape — the logging view drops `tool_calls`, and
tool calls are exactly what the detector reads. They land in two places:

- **`anomalies`** on the stored request detail (success and failure paths), so
  the drawer explains a stuck loop instead of leaving the operator to count
  rows. Clean rows omit the key rather than storing an empty array.
- **`loopWarning`** on the live `recentRequests` entry and, from the list query's
  `json_extract`, on the paged details response — so the table badges the row
  without opening it.

UI: a `loop` chip in the status cell of the requests table, and a "Detected
anomalies" panel in the drawer with severity colouring and the rule/tool/count
line. No schema change: everything lives in the existing detail payload.

Verified end to end on the live gateway: a request whose history repeated
`read({"path":"/a"})` three times stored
`{"rule":"consecutive_tool","severity":"critical","message":"Stuck loop: \"read\"
called with identical arguments 3 times in a row","tool":"read","count":3}`,
the list API returned it as `loopWarning`, the table showed the `loop` badge and
the drawer rendered the anomalies panel. `go test ./...` and `bun test src` stay
green; `make vet-svelte` 69 = baseline.
