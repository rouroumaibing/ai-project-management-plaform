# API 契约（前端消费面）

> 前后端分离后，前端（`frontend/`，Vite+Vue3+TS）仅经 dashboardd 网关（:8086）访问后端；
> dev 环境由 Vite proxy 同源转发（无 CORS 需求），独立部署时经 `-cors-origins` 放行前端 origin。
> 契约来源：真实 handler 读码核实（probes/exploration-fe-split.md）。

## 调用者身份（v0 演示，DEC 假设 D5）

| Header | 含义 |
|---|---|
| `X-Caller-User` | 用户 id（如 `u-zhangsan`） |
| `X-Caller-Role` | `pm` / `dept_lead` / `exec`（决定可见性裁剪级别） |
| `X-Caller-Projects` | 逗号分隔项目 id（PM 级需提供） |

生产须替换为真实身份源注入，前端不得伪造。

## 端点（均经 dashboardd :8086）

### GET /api/entities?project=&type=
返回 `EntityRow[]`（按调用者裁剪；`type` 可选：requirement/task/risk/issue/signal 等）。

```json
{
  "id": "…", "type": "risk", "title": "…", "status": "open", "trust": "…",
  "owner": "…", "scope_project": "project-alpha", "source_system": "tracker",
  "source_ref": "…", "ext": { "severity": "S0", "…": "…" }
}
```
`ext` 为来源结构化投影；风险含 `ext.severity`，信号含 `ext.kind` 与 `ext.evidence[]`：
```json
{ "field": "status", "source_a": "tracker", "value_a": "…", "source_b": "sheet", "value_b": "…" }
```

### GET /api/signals?project=
同上，`type` 固定 `signal`；返回 `EntityRow[]`。

### GET /api/metric?name=&project=
```json
{ "name": "risks_open_s0s1", "project": "project-alpha", "count": 2 }
```
可用指标经 `GET /api/metrics` 列举（口径注册表）。

### GET /connect/blindspots
```json
{ "blind_spots": ["sheet"] }
```
（空盲区时为 `null`，前端按 `|| []` 兜底。）

### GET /render?project=
Spec 服务端渲染 HTML（M7 核心能力，保留）。权限切片随 `X-Caller-Role`；
iframe 无法携带自定义头，前端经 `fetch` + `iframe.srcdoc` 注入身份。

### GET /healthz
网关探活，返回 `ok`。**dashboardd 不再托管静态文件**（`/` 返回 404，前后端分离硬边界）。

## 错误约定

后端错误为纯文本（`http.Error`）+ 5xx 状态码；前端 `api.ts` 统一抛 `Error("<url> <status>")`。
