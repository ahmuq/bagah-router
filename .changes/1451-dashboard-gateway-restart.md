### Dashboard: restart the gateway from Settings (upstream luqman-v1/9router-go#1451)

- Added `POST /api/system/restart` (always-protected behind operator session or CLI token, requiring `application/json` with `{"confirm":"restart"}` and no trailing data).
- Chooses between active supervisor stop (`systemd-user`, `launchd`, `OpenRC`, `runit` so the supervisor restarts the unit without port races) and `updater.RestartSelf` (gated by `updater.RestartSupported()`).
- Registered in both `dashboard.RegisterRoutes` and `SetupDashboardRoutes`, with unit tests and integration tests.
- Settings → Gateway Process adds the Restart Gateway button with double confirmation and authenticated polling until reload.
