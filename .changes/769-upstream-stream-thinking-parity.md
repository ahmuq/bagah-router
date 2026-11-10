### Upstream parity: thinking budgets, deepseek-web envelope, groq effort, TTFT

Four small upstream fixes that apply to code already in this tree. Each is a
behaviour change a client can observe, not a refactor:

- **Output floor for thinking budgets** (upstream `ce62273a`, `1c32395f`). A
  small `max_tokens` used to be consumed whole by reasoning, leaving no room for
  the answer: the thinking pass now reserves an output floor before it hands the
  remaining budget to the model, on both the OpenAI `reasoning` shape and the
  Claude adaptive-thinking path.
- **deepseek-web accepts the object form of `thinking`** (upstream `0fae18fe`).
  The thinking pass rewrites the knob into `{"type":"enabled"|"disabled"}`, but
  the request envelope typed it as a plain `bool`, so `encoding/json/v2` failed
  the whole envelope and the turn returned a 502 before any upstream call. The
  new flag type reads both encodings and treats an object as enabled unless its
  type is `disabled`.
- **Groq gpt-oss reasoning parity** (upstream `fc266828`, `391f25ce`).
  `reasoning_effort` outside `low|medium|high` is folded to the nearest level
  Groq's gpt-oss models accept instead of reaching the wire and answering 400;
  `reasoning_format: parsed` is pinned for JSON-mode requests; and
  `reasoning_content` / `reasoning` / `reasoning_details` echoed on assistant
  history are stripped for the strict providers (groq, mistral, cerebras) that
  reject them. The gpt-oss thinking ladder is narrowed to the three valid
  levels, so the picker stops offering values the backend rejects.
- **TTFT on every streaming lane** (upstream `457ca9e6`). The executor buffer
  now stamps the first-token time on every streaming path, not only the ones
  that happened to note it, so the request detail shows time-to-first-token
  for every executor-backed provider instead of a blank column.

Ports are file-scoped: places where the fork has already diverged
(`internal/thinking` is absent, kimi effort normalisation does not exist here)
are left alone rather than imported wholesale.
