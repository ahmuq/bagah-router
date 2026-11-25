### feat(security): edit guardrail policies in the dashboard (upstream luqman-v1/9router-go#1464)

- Backend (`internal/handlers/dashboard/guardrails.go`): `HandleUpdateGuardrailPolicy` now re-reads the row after the update so the response carries the stored `createdAt`/`updatedAt`/tenant id instead of echoing the timestamp-less request body.
- Frontend (`web/src/components/security/SecurityPanel.svelte`): added per-row edit (pencil) button opening the modal pre-filled with the policy's name, scope, scope id, detectors, action and custom patterns, saving via `api.updateGuardrailPolicy` while preserving `enabled`.
- Added regression test `TestHandleUpdateGuardrailPolicy`.
