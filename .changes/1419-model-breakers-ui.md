### Added

- **Model Breakers dashboard panel** (`web/src/components/ModelBreakerView.svelte`, `web/src/api/client.ts`, `web/src/lib/nav.ts`, `web/src/lib/router.ts`, `web/src/App.svelte`): Ports the per-model circuit breaker management panel from upstream PR #1419 for the already-present `/api/model-breakers` endpoints, allowing operators to filter tracked provider/model pairs, inspect `Serving` / `Cooling` / `Disabled` states, and reset one or all held-back pairs.
- Footer guidance matches fork `#1461` behavior (only model-availability failures count; context-window overflows do not trip the breaker).
