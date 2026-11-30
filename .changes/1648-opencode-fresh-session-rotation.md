### fix(opencode): rotate a fresh free session on the first 429, and name egress exhaustion

Upstream PR #1663 removes the `StableOpenCodeSessionEstablished` gate in `opencodeSessionRotation` and logs `class=egress_quota` vs `class=replay_failed` when the bounded single-replay after session rotation still fails.

- Fork note (`ahmuq/bagah-router`): `bagah-router` calls `rotateOpencodeStableSession(opencodeStableSessionKey(...))` directly without `opencodeSessionRotation`/`StableOpenCodeSessionEstablished` gating, so fresh sessions already rotated on first 429; ported the `egress_quota`/`replay_failed` logging in `forwardOpenCodeRotating` (`internal/proxy/executor/opencode_retry.go`) and added `TestForwardOpenCodeRotating_FreshSessionStopsAfterOneReplay` in `opencode_rotation_test.go`.
