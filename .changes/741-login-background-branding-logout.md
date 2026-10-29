### Login screen: dashboard background, white-label identity, working logout, square icons

- **Background**: the login page now draws the same `.app-bg` layer as the shell, including the
  video variant, so the operator's wallpaper applies before authentication (CSS vars are already
  published globally by `initBackground`).
- **Branding before auth**: new public `GET /api/branding` returns three display strings only
  (`appName`, `appLogoUrl`, `browserTitle`). The login page uses them for the logo, the heading and
  the tab title; `SettingsData` gained typed `AppName`/`AppLogoURL` fields so the endpoint does not
  re-parse the raw blob.
- **Logout**: with login disabled the auth probe answers "not required", and the login screen
  instantly re-entered — logout looked dead. After the logout verb the screen now shows an explicit
  "Open dashboard" card (login-required installs keep the normal password screen). `autoEnter` on
  `LoginView` distinguishes the two.
- **Icon shapes**: the login logo tile and the API-keys empty-state key icon were circles
  (`rounded-full` / `rounded-2xl`); both now use the 12px card token, matching the shell.

Verified: `bun run build`, `vet-svelte` 69/69, `bun test` 646, oxlint clean, dashboard E2E 50/50
against a rebuilt binary, full `go test ./...`, `golangci-lint v2.15.0 --new-from-rev` 0 issues.
