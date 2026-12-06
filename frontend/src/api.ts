// API 契约客户端（契约来源：docs/api.md；实体结构：internal/ledger EntityRow snake_case tag）
// 身份不再由前端伪造：只携带平台签发的 Bearer token，网关验证后注入可信身份。
export interface EntityRow {
  id: string
  type: string
  title: string
  status: string
  trust: string
  owner: string
  scope_project: string
  source_system: string
  source_ref: string
  ext?: Record<string, unknown>
}

export interface Evidence {
  field: string
  source_a: string
  value_a: unknown
  source_b: string
  value_b: unknown
}

export interface SignalRow extends EntityRow {
  ext?: { kind?: string; evidence?: Evidence[] } & Record<string, unknown>
}

export interface MetricResp {
  name: string
  project: string
  count: number
}

export interface BlindspotsResp {
  blind_spots: string[]
}

export interface Identity {
  user: string
  role: string
  projects: string[]
}

export interface PersonalAccess {
  seq: number
  actor: string
  actor_role: string
  subject: string
  entity_id: string
  project: string
  reason: string
  created_at: string
}

const TOKEN_KEY = 'aipm-token'

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) || ''
}

// 孵化期把 token 存 localStorage 仅为跑通链路；生产应改用 HttpOnly cookie / IdP 会话。
export function setToken(token: string): void {
  if (token) localStorage.setItem(TOKEN_KEY, token.trim())
  else localStorage.removeItem(TOKEN_KEY)
}

export function authHeaders(): Record<string, string> {
  const token = getToken()
  return token ? { Authorization: `Bearer ${token}` } : {}
}

export async function whoami(): Promise<Identity> {
  return jget<Identity>('/auth/whoami')
}

export async function accessLog(subject: string): Promise<PersonalAccess[]> {
  return jget<PersonalAccess[]>(`/api/access-log?subject=${encodeURIComponent(subject)}`)
}

export async function jget<T>(url: string): Promise<T> {
  const r = await fetch(url, { headers: authHeaders() })
  if (!r.ok) throw new Error(`${url} ${r.status}`)
  return (await r.json()) as T
}

// /render 为服务端渲染 HTML；iframe 无法携带自定义头，经 fetch+srcdoc 注入渲染结果。
export async function fetchRender(project: string): Promise<string> {
  const r = await fetch(`/render?project=${encodeURIComponent(project)}`, { headers: authHeaders() })
  if (!r.ok) throw new Error(`/render ${r.status}`)
  return r.text()
}
