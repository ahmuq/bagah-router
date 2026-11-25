### Fixed

- **Usage display trillion (`T`) unit and boundary carry-over** (`web/src/lib/compactNumber.ts`): `fmtTokens` now supports trillion (`T`) formatting and carries boundary values cleanly to the next unit (`999,950` -> `1.0M`, `999,950,000` -> `1.0B`, `999,950,000,000` -> `1.0T`), synced with upstream PR #1401. Fork applies this directly inside `compactNumber.ts` (`fmtTokens`), which is the single token formatter used across the Cartethyia UI.
