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
  freshness?: string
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
  groups?: string[]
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

export interface ProvenanceRow {
  field: string
  source_system: string
  source_ref: string
  value: unknown
  as_of: string
}

export interface Touchpoint {
  id: number
  deviation_id: number
  recipient: string
  level: string
  contaminated: boolean
  shadow: boolean
  projection: { key: string; value: string }[]
  created_at: string
}

export interface Effect {
  id: number
  touchpoint_id: number
  correlation_id: string
  status: string
  intent: Record<string, unknown>
}

export interface ActionableRate {
  project: string
  total: number
  actionable: number
  unhandled: number
  rate: number
}

export interface SpecsResp {
  names: string[]
  default: string
}

// 浏览器不持有 token：账号密码交给身份服务，换回 HttpOnly + SameSite=Strict 会话 Cookie。
// 依据：RFC 10017 §6.1（同源第一方应用用 session authentication）。
export function authHeaders(): Record<string, string> {
  return {}
}

export async function login(userId: string, password: string): Promise<Identity> {
  const r = await fetch('/auth/login', {
    method: 'POST',
    credentials: 'include',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ user_id: userId.trim(), password }),
  })
  if (!r.ok) throw new Error(r.status === 401 ? '账号或密码错误' : `登录失败（${r.status}）`)
  return (await r.json()) as Identity
}

export async function logout(): Promise<void> {
  await fetch('/auth/logout', { method: 'POST', credentials: 'include' })
}

export async function whoami(): Promise<Identity> {
  return jget<Identity>('/auth/session')
}

export async function accessLog(subject: string): Promise<PersonalAccess[]> {
  return jget<PersonalAccess[]>(`/api/access-log?subject=${encodeURIComponent(subject)}`)
}

export async function jget<T>(url: string): Promise<T> {
  const r = await fetch(url, { headers: authHeaders(), credentials: 'include' })
  if (!r.ok) throw new Error(`${url} ${r.status}`)
  return (await r.json()) as T
}

export async function jpost<T>(url: string): Promise<T> {
  const r = await fetch(url, { method: 'POST', headers: authHeaders(), credentials: 'include' })
  if (!r.ok) throw new Error(`${url} ${r.status}`)
  return (await r.json()) as T
}

// /render 为服务端渲染 HTML；iframe 无法携带自定义头，经 fetch+srcdoc 注入渲染结果。
export async function fetchRender(project: string): Promise<string> {
  const r = await fetch(`/render?project=${encodeURIComponent(project)}`, { headers: authHeaders(), credentials: 'include' })
  if (!r.ok) throw new Error(`/render ${r.status}`)
  return r.text()
}

export async function getEntity(id: string, project: string): Promise<EntityRow | null> {
  return jget<EntityRow | null>(`/api/entity?id=${encodeURIComponent(id)}&project=${encodeURIComponent(project)}`)
}

export async function getProvenance(id: string, project: string, field: string): Promise<ProvenanceRow[]> {
  return jget<ProvenanceRow[]>(
    `/api/provenance?id=${encodeURIComponent(id)}&project=${encodeURIComponent(project)}&field=${encodeURIComponent(field)}`,
  )
}

export async function specs(): Promise<SpecsResp> {
  return jget<SpecsResp>('/api/specs')
}

export async function planReal(project: string, source: string): Promise<{ touchpoints: Touchpoint[] }> {
  return jpost(`/action/plan-real?project=${encodeURIComponent(project)}&source=${encodeURIComponent(source)}`)
}

export async function approve(
  tpID: number,
  decision: 'approved' | 'rejected',
  reason: string,
  correlation: string,
): Promise<{ ok: boolean }> {
  return jpost(
    `/action/approve?id=${tpID}&decision=${decision}&reason=${encodeURIComponent(reason)}&correlation=${encodeURIComponent(correlation)}`,
  )
}

export async function dispatchApproved(correlation: string): Promise<{ sent: number }> {
  return jpost(`/action/dispatch-approved?correlation=${encodeURIComponent(correlation)}`)
}

export async function touchpoints(project: string): Promise<Touchpoint[]> {
  const r = await jget<{ touchpoints: Touchpoint[] }>(
    `/action/touchpoints?project=${encodeURIComponent(project)}&limit=50`,
  )
  return r.touchpoints || []
}

export async function effects(project: string): Promise<Effect[]> {
  const r = await jget<{ effects: Effect[] }>(`/action/effects?project=${encodeURIComponent(project)}`)
  return r.effects || []
}

export async function actionableRate(project: string): Promise<ActionableRate> {
  return jget<ActionableRate>(`/action/actionable-rate?project=${encodeURIComponent(project)}`)
}

export async function triageSignal(id: string): Promise<{ ok: boolean }> {
  return jpost(`/signal/triage?id=${encodeURIComponent(id)}`)
}

export async function confirmSignal(id: string, asType: 'risk' | 'issue'): Promise<{ risk_id: string }> {
  return jpost(`/signal/confirm?id=${encodeURIComponent(id)}&as=${asType}`)
}

export async function dismissSignal(id: string, reason: string, note: string): Promise<{ ok: boolean }> {
  return jpost(
    `/signal/dismiss?id=${encodeURIComponent(id)}&reason=${encodeURIComponent(reason)}&note=${encodeURIComponent(note)}`,
  )
}

export async function freezeSignal(id: string, source: string): Promise<{ ok: boolean }> {
  return jpost(`/signal/freeze?id=${encodeURIComponent(id)}&source=${encodeURIComponent(source)}`)
}

export async function resumeSignal(id: string): Promise<{ ok: boolean }> {
  return jpost(`/signal/resume?id=${encodeURIComponent(id)}`)
}

export async function resumeStaleSignals(project: string, sources: string[]): Promise<{ resumed: number }> {
  const r = await fetch(`/signal/resume-stale?project=${encodeURIComponent(project)}`, {
    method: 'POST',
    headers: { ...authHeaders(), 'Content-Type': 'application/json' },
    credentials: 'include',
    body: JSON.stringify(sources),
  })
  if (!r.ok) throw new Error(`/signal/resume-stale ${r.status}`)
  return (await r.json()) as { resumed: number }
}

// 不可信字段视觉标记：矛盾 / 陈旧 / MCP 来源都不得被当成已证实事实呈现。
export function isUntrusted(e: EntityRow): boolean {
  const ext = e.ext || {}
  return e.freshness === 'stale'
    || ext.provenance_conflict === true
    || ext.kind === 'contradiction'
    || e.source_system === 'mcp'
}
