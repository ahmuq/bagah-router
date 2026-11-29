export interface ShareModelInfo {
  contextLength?: number
  maxOutputTokens?: number
  reasoning?: boolean
  toolCall?: boolean
  webSearch?: boolean
  capabilities?: { input?: string[]; output?: string[] }
}

export interface PublicShareLink {
  kind: 'enroll' | 'handoff'
  name?: string
  label?: string
  keyPrefix?: string
  dailyLimit?: number
  monthlyLimit?: number
  oneTimeLimit?: number
  requestsPerMinute?: number
  rpm?: number
  tpm?: number
  maxConcurrentRequests?: number
  concurrency?: number
  models: string[]
  modelInfo?: Record<string, ShareModelInfo>
  modelPrefix?: string | null
  notes?: { title?: string; subtitle?: string; body?: string }
  sharePopup?: { enabled: boolean; hasImage: boolean; title?: string | null; body?: string | null }
  expiresAt: string
  baseUrl: string
  canIssue: boolean
  key?: string
  keyName?: string
}

export interface ShareFamilyStats {
  keys?: number
  requests?: number
  promptTokens?: number
  completionTokens?: number
  cost?: number
  lastUsedAt?: string
  totals?: {
    requests: number
    errors: number
    inputTokens: number
    outputTokens: number
    totalTokens: number
    lastHourRequests: number
    todayTokens: number
    monthTokens: number
  }
  recipients?: { total: number; active: number }
  hourly?: { hour: string; requests: number; tokens: number }[]
  models?: { modelId: string; requests: number; tokens: number; avgTokensPerSec: number; avgTtfbMs: number }[]
  clientIps?: { ip: string; requests: number; tokens: number; lastSeenAt: string | null; clientType: string | null }[]
}

export interface IssueShareKeyResult {
  status?: string
  key: string
  keyId?: string
  keyPrefix?: string
  createdAt?: string
  id: string
  name: string
  baseUrl: string
  models: string[]
  rpm: number
  tpm: number
  concurrency: number
  expiresAt: string
}

export interface AuditLogEntry {
  id: string
  actor: string
  action: string
  target?: string
  detail?: string
  createdAt: string
}
