### CI: explicit PGO, E2E harness that knows the chart starts open, lint cleanup

- **PGO is passed explicitly.** `go build -pgo=cmd/9router-go/default.pgo` in the
  Makefile (guarded by a wildcard so a source tarball without the profile still
  builds), the CI build step, the Dockerfile and `build.sh`. Auto mode is silent
  when it does not apply — the failure CI caught was a release binary with no
  `-pgo=` metadata at all — so the profile is now a flag the build either honours
  or fails on.
- **E2E usage-chart harness updated** for the Traffic panel that now starts
  expanded: it reads the toggle's `aria-expanded` instead of testing whether the
  chart is visible yet (during the chart's fetch the panel is open but the SVG is
  not mounted, and the old check closed it and then waited forever). Both
  `usageChartA11y` and `usageChartDuplicateKey` pass locally: 3 tests.
- **Lint:** the vendored-font script imported `writeFileSync` after the Material
  instancing step was removed; the import is gone.

Verification: `bunx oxlint --deny-warnings` clean, `bun test e2e/usageChartA11y.test.ts
e2e/usageChartDuplicateKey.test.ts` 3 pass, `go build -pgo=…` and
`go version -m` reports the profile.
