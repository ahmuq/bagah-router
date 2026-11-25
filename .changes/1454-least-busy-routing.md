### Routing: `least-busy` connection strategy (upstream luqman-v1/9router-go#1454)

- Added `least-busy` / `leastbusy` connection fallback strategy: each request goes to the eligible connection carrying the fewest outstanding requests, spreading multi-key provider load instead of piling onto the first key.
- In-memory, bounded load signal (`LeastBusyTracker`, 4096-entry cap, per-key caps, 10m stale timeout): `Score = in-flight × 1.0 + recent failures (30s) × 0.5`, ties broken randomly.
- Settings → Connection Fallback Strategy exposes `least-busy`.
