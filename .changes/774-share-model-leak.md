### A share page names only the models its link grants

A public share page printed every model the ledger held for the link's key — a
link that granted two models listed eight. The extra names were the operator's
own traffic and the members a combo answered under, renamed into the link's
public prefix: `bansos/deepseek-v4.1-flash:free`, `bansos/MiniMax-M2.7`,
`bansos/DeepSeek-V4-Flash-0731`. That leaks exactly what the prefix exists to
hide, and it happens on a page with no login.

The cause was the mapping, not the fold. `publicizeShareModels` took the ledger's
model column and rewrote *any* value into `<prefix>/<short name>`, so a model the
link never granted still came out looking like one of its own. It now publishes a
row only when that row resolves to one of the link's granted models:

- the granted name itself, and the alias target after any number of hops;
- the bare id an OpenAI-shaped upstream reports (`gpt-4o` for `openai/gpt-4o`),
  which is how a correctly-routed request actually reaches the ledger — without
  it a working link would have published an empty breakdown;
- for a link granted a combo by name, that combo's members, folded into the
  combo's single public name (the ledger records the member, never the combo);
- for a granted pattern (`bansos/claude-*`), the ledger's own id for the rows it
  matches, since there is no single public name to fold onto.

Everything else is dropped rather than renamed. Rows are matched in the link's
public namespace, so the pattern above matches `bansos/claude-sonnet` — the
spelling the page advertises — and the ledger's raw id too.

The scoping applies to every link with a granted model list, prefixed or not: a
handoff page reveals a key the operator also uses, and its stats read the whole
key family. A handoff link therefore scopes by the revealed key's allowlist
(`shareGrantedModels`), because that is the policy the page renders and the
request path enforces; scoping by the link's own (empty) list would publish
everything the operator ever ran on that key. A link that grants no models at all
still means "everything" and keeps the ledger's own names.

Verified end to end through the production router: six seeded model names under
one issued key — two granted (one under its alias and its real path), four not —
answer with exactly the two granted rows and their tokens merged, e.g.
`bansos/DeepSeek-V4.1-Flash-1017` at 1121 requests. Also checked against the
running gateway, then the seeded rows, test links, issued keys and created
aliases were removed from the live database.
