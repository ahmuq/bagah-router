### Dashboard: Escape goes through the dialog stack in hand-rolled modals (upstream luqman-v1/9router-go#1452)

- `AddConnectionModal`, `EditConnectionModal`, `ChangelogModal`, `UpdateModal`, and `MediaProviderDetail`'s add-connection dialog now register with `pushEscapeHandler` from `web/src/lib/ui/escapeStack.ts` so pressing Escape closes only the topmost dialog.
