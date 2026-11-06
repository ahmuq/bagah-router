### feat(tunnel): implement Cloudflare Tunnel, and expose repair-origin

Ports upstream [#812](https://github.com/luqman-v1/9router-go/pull/812).

- `internal/tunnel` gains cloudflared process management (quick, named and
  auto-provisioned modes), the Cloudflare API client for named tunnels, the
  state file, the PID probe, the health check, and the watchdog that rebuilds a
  dropped tunnel.
- Tailscale detection, login, funnel start/stop and the daemon probes now live
  in `internal/tunnel/tailscale.go`. The dashboard handlers are HTTP adapters
  over that API; the endpoints and their payloads are unchanged.
- `POST /api/tunnel/enable` now starts a connector instead of answering 400
  "not yet supported". It takes the form payload — `shortId`, `token`,
  `customDomain`, `protocol`, `cfApiToken`, `cfAccountId`, `cfZone` — and
  persists the credentials a restore or a repair needs.
- `GET /api/tunnel/status` reports the live process state rather than trusting
  the stored URL: a settings flag with no connector is a dead tunnel, and the
  dashboard now says so.
- `POST /api/tunnel/repair-origin` rewrites the ingress rule to point at this
  gateway's own origin. Separate from enable, because an operator who moved the
  gateway to a new port needs the rule fixed without tearing the tunnel down.
- `Menu` gains an `iconOnly` prop so a row's overflow menu can sit beside a copy
  button without reading as a different kind of control.
