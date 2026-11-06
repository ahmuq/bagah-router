### CI: two reachable vulnerabilities, a missing icon mapping, and a test-only race

Three red checks, three causes; none was flaky infrastructure.

- **govulncheck** flagged `github.com/andybalholm/brotli` v1.2.0 (excessive
  memory allocation on crafted streams, fixed in v1.2.7) and
  `github.com/klauspost/compress` v1.19.1 (panic on two-block frames, fixed in
  v1.20.2). Both reach the binary through `bogdanfinn/fhttp`. Bumped to the
  fixed versions; `go mod tidy` leaves the module graph coherent and
  `govulncheck ./...` now reports *no vulnerabilities found*.
- **Test web** failed on the icon-map guard: the stuck-loop badge added with
  the loop detector asks for `loop`, which had no Material→Lucide entry. Mapped
  to Lucide `Repeat` (the guard exists precisely so an unmapped name fails the
  build instead of rendering a neutral circle).
- **Test with race detector** caught `TestCodebuddyTelemetryOnlyForCN`: the test
  appended to `reports` from an `httptest` handler goroutine and swapped the
  package-level `codebuddyReportURL` while a fire-and-forget send was reading
  it. The test now guards its shared values with a mutex and installs the test
  endpoint through a setter; production reads the URL through an RWMutex-guarded
  accessor, so a test swap can never race a live send. The lifecycle dedupe map
  was already mutex-guarded and is now swapped under that same lock.

Verified: `go test -race ./internal/proxy/executor/` green, `go test ./...`
green, the integration suite green, `bun test src` 645 pass, `bun run build` and
`make vet-svelte` 69 = baseline, and `govulncheck ./...` clean.
