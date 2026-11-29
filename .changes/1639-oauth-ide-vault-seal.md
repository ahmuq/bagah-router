### Fixed

- **IDE OAuth vault sealing (Windsurf, Trae, Zed)**: `HandleWindsurfExchange`, `HandleTraeExchange`, and `HandleZedExchange` now create and update connections via `Repo` vault APIs so credentials stay sealed at rest under `ROUTER_MASTER_KEY`, and Trae relogin without a refresh token preserves the existing sealed `refreshToken`.

- Fork note (`ahmuq/bagah-router`): adapted `trae.go` (`ReplaceProviderConnectionPayload`, `ResolveDefaultPriority`, `CreateProviderConnectionFull`) to `bagah-router`'s non-context `db.Repo` signatures.
