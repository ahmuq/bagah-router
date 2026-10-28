### Share-link editing moves into a modal

Edit used to load the link into the inline create form: clicking Edit turned the page's "New share
link" form into an edit form and scrolled to it, which made the list look like a consequence of the
form and left no clear way back to "create".

- The page now shows the list plus an always-empty **New share link** form; **Edit** opens a
  dedicated dialog (code in the header, fields scroll inside, Cancel / Update link in the footer).
- Both forms share one field snippet bound to separate form objects, so create and edit never
  overwrite each other's draft.
- The dialog closes on Escape and backdrop click (disabled while a save is in flight), matching the
  dashboard's other dialogs.
- Behaviour is unchanged: expiry defaults to "Keep current" while editing, kind and handoff key stay
  immutable, prefix/limits/notes travel as before, and handoff links still apply the model list to
  the revealed key.

Verified: `bun run build`, icon-map test, `vet-svelte` 69/69, `bun test` 646, oxlint clean, and the
full dashboard E2E suite (50 pass, 0 fail) against a freshly built binary.
