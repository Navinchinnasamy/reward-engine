import type { AuditEntry, Campaign, Dashboard, Dataset, DryRunReport, EvaluationResult, Meta, Reward } from './types'

export interface FieldError { field: string; message: string }

export class ApiError extends Error {
  status: number
  code: string
  fields: FieldError[]
  constructor(status: number, code: string, message: string, fields: FieldError[] = []) {
    super(message)
    this.status = status
    this.code = code
    this.fields = fields
  }
}

const SETTINGS_KEY = 'reward-engine.settings'
export interface Settings { apiKey: string; user: string }

export function loadSettings(): Settings {
  try {
    const s = JSON.parse(localStorage.getItem(SETTINGS_KEY) || '{}')
    return { apiKey: s.apiKey || '', user: s.user || 'maker' }
  } catch {
    return { apiKey: '', user: 'maker' }
  }
}

export function saveSettings(s: Settings) {
  localStorage.setItem(SETTINGS_KEY, JSON.stringify(s))
}

async function request<T>(method: string, path: string, body?: unknown, form?: FormData): Promise<T> {
  const s = loadSettings()
  const headers: Record<string, string> = { 'X-User': s.user }
  if (s.apiKey) headers['X-API-Key'] = s.apiKey
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const res = await fetch(path, { method, headers, body: form ?? (body !== undefined ? JSON.stringify(body) : undefined) })
  const text = await res.text()
  const data = text ? JSON.parse(text) : {}
  if (!res.ok) {
    const e = data.error || {}
    throw new ApiError(res.status, e.code || 'error', e.message || res.statusText, e.fields || [])
  }
  return data as T
}

export interface DryRunInput {
  campaignIds?: number[]
  includeActive?: boolean
  draft?: Campaign
  dataset?: string
  transactions?: unknown[]
}

export const api = {
  meta: () => request<Meta>('GET', '/api/v1/meta'),
  dashboard: () => request<Dashboard>('GET', '/api/v1/dashboard'),
  campaigns: (status?: string, q?: string) => {
    const p = new URLSearchParams()
    if (status) p.set('status', status)
    if (q) p.set('q', q)
    return request<{ items: Campaign[] }>('GET', '/api/v1/campaigns?' + p.toString()).then((r) => r.items)
  },
  campaign: (id: number) => request<Campaign>('GET', `/api/v1/campaigns/${id}`),
  createCampaign: (c: Campaign) => request<Campaign>('POST', '/api/v1/campaigns', c),
  updateCampaign: (id: number, c: Campaign) => request<Campaign>('PUT', `/api/v1/campaigns/${id}`, c),
  validateCampaign: (c: Campaign) => request<{ valid: boolean }>('POST', '/api/v1/campaigns/validate', c),
  action: (id: number, action: string, note = '', version?: number) => request<Campaign>('POST', `/api/v1/campaigns/${id}/actions/${action}`, { note, version }),
  clone: (id: number, code: string, name?: string) => request<Campaign>('POST', `/api/v1/campaigns/${id}/clone`, { code, name }),
  audit: (id: number) => request<{ items: AuditEntry[] }>('GET', `/api/v1/campaigns/${id}/audit`).then((r) => r.items),
  evaluate: (txn: unknown) => request<EvaluationResult>('POST', '/api/v1/evaluate', txn),
  reverse: (txnId: string, reason: string) => request<{ reversed: number; releasedBudget: number }>('POST', `/api/v1/transactions/${encodeURIComponent(txnId)}/reverse`, { reason }),
  rewards: (q: Record<string, string | number | undefined>) => {
    const p = new URLSearchParams()
    Object.entries(q).forEach(([k, v]) => v !== undefined && v !== '' && p.set(k, String(v)))
    return request<{ items: Reward[]; total: number }>('GET', '/api/v1/rewards?' + p.toString())
  },
  datasets: () => request<{ items: Dataset[] }>('GET', '/api/v1/dry-run/datasets').then((r) => r.items),
  dryRun: (input: DryRunInput) => request<DryRunReport>('POST', '/api/v1/dry-run', input),
  dryRunCSV: (file: File, input: DryRunInput) => {
    const f = new FormData()
    f.append('file', file)
    if (input.campaignIds?.length) f.append('campaignIds', input.campaignIds.join(','))
    if (input.includeActive) f.append('includeActive', 'true')
    if (input.draft) f.append('draft', JSON.stringify(input.draft))
    return request<DryRunReport>('POST', '/api/v1/dry-run/csv', undefined, f)
  },
}
