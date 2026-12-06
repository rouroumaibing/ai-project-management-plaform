# API 契约（前端消费面）

> 前后端分离后，前端（`frontend/`，Vite+Vue3+TS）仅经 dashboardd 网关（:8086）访问后端；
> dev 环境由 Vite proxy 同源转发（无 CORS 需求），独立部署时经 `-cors-origins` 放行前端 origin。
> 契约来源：真实 handler 读码核实（probes/exploration-fe-split.md、probes/exploration-triad.md）。

## 身份认证（plan.md gate #7：禁止共享凭据）

所有 `/api/*`、`/connect/*`、`/render` 必须带 `Authorization: Bearer <token>`。
token 由平台身份服务 `authd`（:8087）校验：`POST /auth/whoami` 返回 `{user, role, projects}`。

- 浏览器：`X-Caller-*` 头**不再由前端提供**。网关验证 token 后删除这些头，再注入自身计算的可信身份；伪造头无效（smoke 有断言）。
- MCP：每个 agent 实例自己的 `.env`（`cmd/mcpd/.env`，已 gitignore）提供 `AIPM_MCP_TOKEN` / `AIPM_AUTH_URL`，启动时经 whoami 交换为同一 `Caller`；模板 `cmd/mcpd/.env.example` 入库，真实凭证永不入库。
- DB 只存 `sha256(token)`；明文 token 只在注入的 secret 文件中。
- dev fixture（`fixtures/auth-users.json`）仅供本地冒烟，**禁止用于生产**。

| 失败 | 状态 |
|---|---|
| 无/错/失效 token | 401 |
| 查他人访问日志 | 403 |

## 端点（均经 dashboardd :8086）

### POST /auth/whoami（经反代）
请求头 `Authorization: Bearer <token>`，返回：
```json
{ "user": "u-zhangsan", "role": "pm", "projects": ["project-alpha"] }
```
网关自有的 `Bearer` 校验复用同一实现（`internal/auth.AuthenticateRemote`）。

### GET /api/entities?project=&type=
返回 `EntityRow[]`（按调用者裁剪；`type` 可选：requirement/task/risk/issue/signal 等）。

```json
{
  "id": "…", "type": "risk", "title": "…", "status": "open", "trust": "…",
  "owner": "…", "scope_project": "project-alpha", "source_system": "tracker",
  "source_ref": "…", "ext": { "severity": "S0", "…": "…" }
}
```
`ext` 为来源结构化投影，保留来源特有字段；跨包高频键在 `internal/ledger/ext.go` 单点定义并走访问器（`SeverityOf` / `KindOf` / `EvidenceOf`）：

| 键 | 类型 | 含义 | 主要消费方 |
|---|---|---|---|
| `severity` | string（S0–S3） | 风险严重度 | semantic 指标、action 规则 |
| `kind` | string | 信号类型：contradiction / staleness / process_fact | spec、前端 |
| `evidence` | `Evidence[]` | 矛盾信号双来源原值投影（无自由文本结论） | 前端信号页 |
| `mitigation` | string | 缓解措施（S0/S1 必填，缺失即偏差） | action |
| `subject_refs` | string[] | 信号指向的实体 id | signal、spec |

`evidence[]` 结构：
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

### GET /api/access-log?subject=
返回被访问人本人的个人任务明细访问记录（design.md C6 ⑤）；`subject` 必须等于 token 中的 user，否则 403。
```json
[{ "seq": 1, "actor": "u-zhangsan", "actor_role": "pm", "subject": "u-lisi",
   "entity_id": "…", "project": "project-alpha", "reason": "personal_task_detail", "created_at": "…" }]
```
每次 `Query` 返回 task 明细时同步写记录与审计链；审计写失败即查询失败。

### GET /connect/blindspots
```json
{ "blind_spots": ["sheet"] }
```
（空盲区时为 `null`，前端按 `|| []` 兜底。）

### GET /render?project=
Spec 服务端渲染 HTML（M7 核心能力，保留）。Spec 从 Git 管理的 YAML 文件加载（`specs/*.yaml`，
由 dashboardd `-spec` 指定，缺省 `specs/iteration-risk-overview.yaml`）；启动期加载 + 校验，
语法错误或指标未注册直接 fail-fast，不产半渲染页。权限切片随网关注入的 token 身份；
iframe 无法携带自定义头，前端经 `fetch` + `iframe.srcdoc` 注入渲染结果。

### GET /healthz
网关探活，返回 `ok`。**dashboardd 不再托管静态文件**（`/` 返回 404，前后端分离硬边界）。

## 错误约定

后端错误为纯文本（`http.Error`）+ 401/403/5xx；前端 `api.ts` 统一抛 `Error("<url> <status>")`。
