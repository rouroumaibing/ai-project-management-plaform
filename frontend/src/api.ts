// API 契约客户端（契约来源：docs/api.md；实体结构：internal/ledger EntityRow snake_case tag）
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

// v0 演示身份切换器（DEC 假设 D5：生产替换为真实身份源）
export type CallerKey = 'pm' | 'dept' | 'exec'

const CALLERS: Record<CallerKey, Record<string, string>> = {
  pm: { 'X-Caller-User': 'u-zhangsan', 'X-Caller-Role': 'pm', 'X-Caller-Projects': 'project-alpha' },
  dept: { 'X-Caller-User': 'u-dept-lead', 'X-Caller-Role': 'dept_lead' },
  exec: { 'X-Caller-User': 'u-exec', 'X-Caller-Role': 'exec' },
}

let caller: CallerKey = 'pm'
export function setCaller(k: CallerKey): void {
  caller = k
}
export function callerHeaders(): Record<string, string> {
  return CALLERS[caller]
}

export async function jget<T>(url: string): Promise<T> {
  const r = await fetch(url, { headers: callerHeaders() })
  if (!r.ok) throw new Error(`${url} ${r.status}`)
  return (await r.json()) as T
}

// /render 为服务端渲染 HTML；iframe 无法携带自定义头，经 fetch+srcdoc 注入调用者身份
export async function fetchRender(project: string): Promise<string> {
  const r = await fetch(`/render?project=${encodeURIComponent(project)}`, { headers: callerHeaders() })
  if (!r.ok) throw new Error(`/render ${r.status}`)
  return r.text()
}
