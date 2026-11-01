/**
 * Toast copy for a model probe.
 *
 * The operator's question after a failed test is "what did the provider
 * actually say" — so the title names the model that was probed and the body is
 * the upstream sentence itself, unedited. A pass answers the other question:
 * how fast, and what came back. The reported model is deliberately shown
 * verbatim and never replaced by the requested id; a probe answered by a
 * different model than it asked for is the finding, and normalising it would
 * erase the only evidence.
 */

export interface ProbeToast {
  readonly title: string
  readonly detail: string
  readonly copyText: string
}

/** `ms` below a second, `s` above — the same scale the reference uses. */
export function formatProbeDuration(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms)) return '—'
  if (ms < 1000) return `${Math.round(ms)}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

export function probeFailureToast(
  providerId: string,
  modelId: string,
  error: string | null | undefined,
): ProbeToast {
  const detail = error?.trim() ?? ''
  const body = detail.length > 0 ? detail : 'Unknown error'
  const title = `${providerId}/${modelId} probe failed`
  return { title, detail: body, copyText: `${title}\n${body}` }
}

export function probeSuccessToast(
  providerId: string,
  modelId: string,
  latencyMs: number | null | undefined,
  sample?: string | null,
  reportedModel?: string | null,
): ProbeToast {
  const title = `${providerId}/${modelId} · END ${formatProbeDuration(latencyMs)}`
  const reported = reportedModel?.trim() ?? ''
  const text = sample?.trim() ?? ''
  const lines: string[] = []
  if (reported.length > 0) lines.push(`Upstream answered as ${reported}`)
  lines.push(text.length > 0 ? text : 'No sample text in the response.')
  return {
    title,
    detail: lines.join('\n'),
    copyText: `${title}\n${lines.join('\n')}`,
  }
}
