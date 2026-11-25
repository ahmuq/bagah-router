### Added / Fixed

- **Edit and cleanly delete custom models** (`web/src/components/connections/AddCustomModelModal.svelte`, `ProviderDetailView.svelte`, `web/src/lib/customModelEdit.ts`): Custom models can now be edited via an edit icon button on each custom model card, and deleting custom models (single or bulk) prunes their IDs from `disabledModels` so deleted custom models do not reappear under "Disabled models" (`Refs #1309`, upstream PR #1311).

Fork adaptations:
- Uses Cartethyia `<Icon name="edit" size={13} />` and preserves existing `notifications` toast feedback on delete.
- Preserves any backend-stored OpenRouter `extraBody` object on edit rather than overwriting it with `null` (fork `AddCustomModelModal.svelte` omits `ExtraBodyField` and `modelTypeOptions`).
- Omitted upstream Playwright e2e file (`web/e2e/customModelEditDelete.test.ts`).
