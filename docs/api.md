# API 契约（前端消费面）

> 前后端分离后，前端（`frontend/`，Vite+Vue3+TS）仅经 dashboardd 网关（:8086）访问后端；
> dev 环境由 Vite proxy 同源转发（无 CORS 需求），独立部署时经 `-cors-origins` 放行前端 origin。
> 契约来源：真实 handler 读码核实（probes/exploration-fe-split.md、probes/exploration-triad.md）。

## 身份认证（plan.md gate #7：禁止共享凭据）

两条入口，身份都在服务端计算，前端与内部服务都不自报：

| 调用方 | 凭证 | 校验路径 |
|---|---|---|
| 浏览器（第一方 Web） | 账号密码 → `aipm_session` Cookie（HttpOnly + SameSite=Strict；生产加 Secure 与 `__Host-` 前缀） | `/auth/login` → `/auth/session` → 网关注入可信身份 |
| MCP / CLI | 个人 Bearer token（来自各自 `.env`，不入库） | `/auth/whoami` → 网关注入可信身份 |

依据 RFC 10017 §6.1：同源第一方 Web 应用使用 session authentication，不把 bearer token 交给浏览器；
RFC 9700 禁用 Password Grant / Implicit 与浏览器长期持 token。口令在 secret 文件中以 bcrypt 哈希落库，
会话凭证库内只存 `sha256(token)`；密码连续失败 5 次锁定 15 分钟（单机，生产需分布式限流）。

- `X-Caller-*` 头**从不由前端提供**：网关验证后删除这些头，再注入自身计算的可信身份；伪造头无效。
- 独立部署跨源时网关返回 `Access-Control-Allow-Credentials: true`，且只允许 `-cors-origins` 中精确列出的 origin。
- dev fixture（`fixtures/auth-users.json`）仅供本地冒烟，**禁止用于生产**（含演示口令）。

| 失败 | 状态 |
|---|---|
| 无/错/失效会话或 token | 401 |
| 错误口令 / 账号锁定 | 401（不区分，防探测） |
| 查他人访问日志 | 403 |

## 端点（均经 dashboardd :8086）

### POST /auth/login（经反代，公开）
请求 `{ "user_id": "admin", "password": "admin" }`，返回身份 JSON，并下发会话 Cookie。
本地默认演示账号为 `admin` / `admin`（PM，可见 project-alpha）；`u-zhangsan`、`u-exec` 等账号保留用于冒烟与管理层遮蔽验证。这些口令仅用于本地 fixture，生产由 IdP/secret 提供。
Cookie 属性：`Path=/`、`HttpOnly`、`SameSite=Strict`，生产环境由 `AIPM_COOKIE_SECURE=true` 追加 `Secure` 与 `__Host-` 前缀。

### POST /auth/logout（经反代）
撤销服务端会话并清除 Cookie；退出后旧 Cookie 立即失效。

### GET /auth/session（经反代，前端会话校验）
携带会话 Cookie，返回 `{ "user", "role", "projects", "groups" }`；401 表示未登录或已过期。

### POST /auth/whoami（经反代，MCP/CLI）
请求头 `Authorization: Bearer <token>`，返回同样结构。网关自有校验复用 `internal/auth.AuthenticateRemote`。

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

### GET /api/specs
返回 Spec 注册表元数据（只读）。注册 ≠ 发布：切换默认 Spec 是部署期 `-spec-name` 显式动作。
```json
{ "names": ["backup", "default"], "default": "default" }
```

### GET /api/entity?id=&project=
返回单个实体（`EntityRow` 或 `null`）。与列表共用语义层 scope 裁剪；越权返回 `null` 而非 404，
避免暴露实体存在性。个人任务明细同样写个人访问日志。

### GET /api/provenance?id=&project=&field=
返回该实体某字段的全部来源原值（字段级证据回放；原值并陈，不静默裁决）。
实体不可见时返回空数组。
```json
[{ "field": "status", "source_system": "tracker", "source_ref": "REQ-101",
   "value": "in_progress", "as_of": "2026-12-06T00:00:00Z" }]
```

### 动作层 `/action/*`（经 dashboardd 反代 actiond）
所有写操作同经 Bearer 身份校验；网关注入可信 `X-Caller-User`，执行门在 actiond 服务端。

| 方法 | 端点 | 语义 |
|---|---|---|
| GET | `/action/touchpoints?project=&limit=` | 触达记录（结构化 KV 投影，无自由文本） |
| POST | `/action/evaluate?project=` | 规则评估，幂等建偏差 |
| POST | `/action/dispatch?project=&source=` | 影子触达，零真实发送 |
| POST | `/action/transition?id=&to=` | 偏差状态机 |
| POST | `/action/plan-real?project=&source=` | 生成真实计划 + 效果意图，**不发送**；受 `AIPM_REAL_TOUCH` 执行门控制 |
| POST | `/action/approve?id=&decision=&reason=&correlation=` | 人工决定（approved/rejected），与模型提议分记录 |
| POST | `/action/dispatch-approved?correlation=` | 先全量校验审批再发送；无发送通道时拒绝 |
| GET | `/action/effects?project=` | 效果意图状态与 correlation ID |
| GET | `/action/actionable-rate?project=` | 可行动率（分母含未处置） |

默认：`AIPM_REAL_TOUCH` 未设置 ⇒ 计划与分发均失败；`AIPM_TOUCH_SENDER` 未设置 ⇒ 无发送通道。
两个开关必须同时显式打开，且 L2/L3 必须审批，才可能产生真实动作。

### 信号层 `/signal/*`（经 dashboardd 反代 signald）

所有写操作经 Bearer 身份校验；状态机在 signald 服务端执行，前端不能绕过 `new → triaged → confirmed/dismissed`。

| 方法 | 端点 | 语义 |
|---|---|---|
| POST | `/signal/scan?project=` | 矛盾扫描（兼容入口；常用列表走 `/api/signals`） |
| POST | `/signal/staleness?project=` | 盲区转 staleness 信号，并冻结来源命中的既有信号 |
| POST | `/signal/process-facts?project=` | 过程事实检出 |
| POST | `/signal/triage?id=` | `new → triaged`，重复认领幂等 |
| POST | `/signal/confirm?id=&as=risk|issue` | 仅 `triaged` 可确认，生成 risk/issue 并双向挂链 |
| POST | `/signal/dismiss?id=&reason=&note=` | 仅 `triaged` 可驳回；`other` 必附文本 |
| POST | `/signal/freeze?id=&source=` | `new|triaged → stale_frozen`，冻结期禁止假确认/假驳回 |
| POST | `/signal/resume?id=` | `stale_frozen → new`，重新进入分诊队列 |
| POST | `/signal/resume-stale?project=` | body 为来源数组（如 `["sheet:stale"]`），批量恢复冻结信号 |

`stale_frozen` 是计时暂停态，不是终态；恢复后必须重新 triage 才能确认/驳回。

## 错误约定

后端错误为纯文本（`http.Error`）+ 401/403/5xx；前端 `api.ts` 统一抛 `Error("<url> <status>")`。
