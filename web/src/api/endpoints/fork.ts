import type { AuditLogEntry, IssueShareKeyResult, PublicShareLink, ShareFamilyStats } from '../fork_types'
import type { ModelBreakerStatusResponse } from '../types'
import { ApiError, getStoredAPIKey, handleUnauthorized, request, responseErrorMessage } from '../runtime'

async function postMultipart(path: string, file: File): Promise<unknown> {
  const token = getStoredAPIKey()
  const body = new FormData()
  body.append('file', file)
  const res = await fetch(path, {
    method: 'POST',
    ...(token ? { headers: { Authorization: `Bearer ${token}` } } : {}),
    body,
  })
  if (res.status === 401) handleUnauthorized(path)
  if (!res.ok) throw new ApiError(await responseErrorMessage(res), res.status)
  return res.json()
}

const forkEndpoints = {
  /** Bans a key: the row stays, the reason is recorded, the door refuses. */
  banApiKey: (id: string, reason: string, durationMinutes: number) =>
    request<{ status: string; id: string; reason: string; bannedUntil: string }>(
      `/api/keys/${encodeURIComponent(id)}/ban`,
      { method: 'POST', body: JSON.stringify({ reason, durationMinutes }) },
    ),
  unbanApiKey: (id: string) =>
    request<{ status: string; id: string }>(`/api/keys/${encodeURIComponent(id)}/ban`, { method: 'DELETE' }),
  getBannedKeys: () =>
    request<{
      banned: Array<{
        id: string
        name: string
        keyDisplay: string
        reason: string
        bannedUntil: string
        permanent: boolean
      }>
    }>('/api/keys/banned'),
  /**
   * Overrides one model's declared ceilings. Both numbers at 0 clears the
   * override and restores the catalog.
   */
  setModelLimits: (payload: {
    provider: string
    model: string
    contextWindow: number
    maxOutput: number
    vision?: boolean
    search?: boolean
    reasoning?: boolean
    jailbreak?: boolean
    tools?: boolean
  }) =>
    request<{ status: string; cleared?: boolean }>('/api/models/limits', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  /** Share links: enrollment URLs that hand a recipient one key. */
  getShareLinks: () =>
    request<{
      links: Array<{
        code: string
        kind?: string
        label: string
        createdAt: string
        expiresAt: string
        status: string
        url: string
        models?: string[]
        rpm?: number
        tpm?: number
        concurrency?: number
      }>
    }>('/api/share-links'),
  createShareLink: (payload: {
    kind?: 'enroll' | 'handoff'
    keyId?: string
    label?: string
    expiresInHours?: number
    models?: string[]
    rpm?: number
    tpm?: number
    concurrency?: number
    dailyLimit?: number
    monthlyLimit?: number
    oneTimeLimit?: number
    notes?: { title?: string; subtitle?: string; body?: string }
    modelPrefix?: string
  }) =>
    request<{ status: string; code: string; url: string; expiresAt: string }>('/api/share-links', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  revokeShareLink: (code: string) =>
    request<{ status: string; revoked: boolean }>(`/api/share-links/${encodeURIComponent(code)}`, {
      method: 'DELETE',
    }),
  updateShareLink: (
    code: string,
    payload: {
      label?: string
      expiresInHours?: number
      models?: string[]
      rpm?: number
      tpm?: number
      concurrency?: number
      dailyLimit?: number
      monthlyLimit?: number
      oneTimeLimit?: number
      notes?: { title?: string; subtitle?: string; body?: string }
      modelPrefix?: string
    },
  ) =>
    request<{ status: string; code: string; changed: string[] }>(
      `/api/share-links/${encodeURIComponent(code)}`,
      { method: 'PUT', body: JSON.stringify(payload) },
    ),
  purgeShareLink: (code: string) =>
    request<{ status: string; deleted: boolean }>(`/api/share-links/${encodeURIComponent(code)}/purge`, {
      method: 'DELETE',
    }),
  getPublicShareLink: (code: string) =>
    request<PublicShareLink>(`/api/share-links/public/${encodeURIComponent(code)}`),
  getShareStats: (code: string) =>
    request<ShareFamilyStats>(`/api/share-links/public/${encodeURIComponent(code)}/stats`),
  issueShareKey: (code: string, name: string) =>
    request<IssueShareKeyResult>(`/api/share-links/public/${encodeURIComponent(code)}/issue`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  getGatewaySwitch: () => request<{ paused: boolean }>('/api/gateway/switch'),
  setGatewaySwitch: (paused: boolean) =>
    request<{ status: string; paused: boolean }>('/api/gateway/switch', {
      method: 'PUT',
      body: JSON.stringify({ paused }),
    }),
  getSystemHealth: () =>
    request<{
      uptimeSeconds: number
      rssBytes?: number
      cpuPercent?: number
      goroutines: number
      goVersion: string
      platform: string
      cpuCount: number
      pid: number
    }>('/api/system/health'),
  getApiKeyBudget: (id: string) =>
    request<{
      armed: boolean
      limitMicros: number
      limitTokens: number
      period: string
      alertPct: number
      hardCutoff: boolean
      spentMicros: number
      spentTokens: number
      remainingMicros: number
      remainingTokens: number
      status: 'ok' | 'warning' | 'exhausted'
      resetAt?: string
      note?: string
    }>(`/api/keys/${id}/budget`),
  getPublicBranding: () =>
    request<{
      appName?: string
      appLogoUrl?: string
      browserTitle?: string
      appBackgroundUrl?: string
      appBackgroundType?: string
      appBackgroundRevision?: number
    }>('/api/branding'),
  uploadBackground: async (
    file: File,
  ): Promise<{ status: string; url: string; mediaType: string; revision: number }> => {
    const res = await postMultipart('/api/settings/background', file)
    return res as { status: string; url: string; mediaType: string; revision: number }
  },
  clearBackground: () =>
    request<{ status: string }>('/api/settings/background', { method: 'DELETE' }),
  getRequestPayload: (id: string) =>
    request<any>(`/api/usage/request-details/${encodeURIComponent(id)}/payload`),
  getPayloadStats: () =>
    request<{ liveRows?: number; liveBytes?: number; diskFiles?: number; diskBytes?: number }>('/api/payloads/stats'),
  reclaimPayloads: () => request<any>('/api/payloads/reclaim', { method: 'POST' }),
  getAuditLogs: (limit = 50, cursor = '', action = '', actor = '') => {
    const q = new URLSearchParams({ limit: String(limit) })
    if (cursor) q.set('cursor', cursor)
    if (action) q.set('action', action)
    if (actor) q.set('actor', actor)
    return request<{ entries?: AuditLogEntry[]; nextCursor?: string }>(`/api/audit-logs?${q.toString()}`)
  },
  getModelBreakers: () => request<ModelBreakerStatusResponse>('/api/model-breakers'),
  resetModelBreaker: (provider: string, model: string) =>
    request<{ status: string }>(
      `/api/model-breakers/${encodeURIComponent(provider)}/${encodeURIComponent(model)}/reset`,
      { method: 'POST' },
    ),
  resetAllModelBreakers: () =>
    request<{ status: string }>('/api/model-breakers/reset', { method: 'POST' }),
}

export default forkEndpoints
