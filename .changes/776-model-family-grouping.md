### Model lists group by model family, not by connection prefix

A model list bucketed every id by its first path segment. That is the
*connection* prefix, and it reads correctly only for a registered provider
(`openai/gpt-4o` → "openai"). A custom node is the case it gets wrong: prefix
`ahmuq` serving `ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017`,
`ahmuq/river/z-ai/GLM-5.3-Flash` and `ahmuq/MiniMax-M2.7` put DeepSeek, GLM and
MiniMax into a single bucket named "ahmuq" — the one thing the operator already
knows, leaving the rows indistinguishable.

`web/src/lib/modelFamilies.ts` now derives the family from the model: a vendor
path segment wins because it is the explicit statement (`deepseek-ai`, `z-ai`,
`anthropic`, `meta-llama`), and when the path carries none the model id itself
is tried (`claude-opus-5-5`, `muse-spark-1.2`, `gemini-4-argon-high`). Ids
nothing recognises fall into `Other`, which sorts last so it never pushes a real
family down the list. `familyLabels` shortens a row to the model's own id —
unless two rows would collide (`openai/gpt-4o` and `azure-openai/gpt-4o` keep
their full ids), because two identical labels are worse than a long one.

Where it applies:

- **Provider detail** — the model grid gains a `Grouped` / `Raw` toggle, shown
  only when the list actually spans more than one family. Both branches get it:
  a compatible node renders its own row list, a registered provider its grid, and
  the toggle did nothing until it was wired into the branch that was on screen.
  Grouping reads `toolbarRows`, the set that branch renders, not the other one.
- **Model Lab picker** — grouped by family with the same toggle, replacing the
  first-segment grouping that made a custom node one bucket.
- **Share page** — the existing grouped view used the same first-segment rule, so
  a link granting a custom provider printed one card named after the prefix. It
  now uses the family, matching the dashboard.

Verified: `bun test src` (671 pass, 14 of them new for the classifier and the
label collapse), `bun run ratchet:svelte` (69 = baseline), `bunx oxlint
--deny-warnings`, `bun run build` (4.9 MB `dist`), `make build`, then in a real
browser against the running gateway — a node with a DeepSeek and a GPT row shows
`DEEPSEEK 1` / `OPENAI 1` and flattens when `Raw` is selected; the lab picker
lists `Claude 5, DeepSeek 23, Gemini 4, GLM 12, Grok 1, Kimi 8, MiniMax 7,
Nemotron 1` with `ahmuq/river/deepseek-ai/...` under DeepSeek.
