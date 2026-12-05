# 探索记录：前后端分离（fe-split）

> automation-task-execution Phase 1。全部结论经真实代码/命令核实，非推测。

## 一、现状架构（读码核实）

- 前端：`web/index.html` + `web/signals.html`，原生 HTML+JS，fetch 相对路径（同源）。
- 托管：`cmd/dashboardd/main.go:70` `http.FileServer(http.Dir(*webDir))` 托管 `web/`，`-web` flag 默认 `web`。
- 网关：dashboardd :8086 反代 `/api/` → semanticd :8082、`/connect/`（StripPrefix）→ connectord :8081、`/render` SSR（M7 spec 引擎）。
- 真源约束：M7 取舍 3「服务端渲染而非重前端框架」——`/render` 保留，不属分离范围。

## 二、API 契约（读 handler + 结构体 json tag 核实）

| 端点（经 dashboardd） | 方法 | 入参 | 响应 |
|---|---|---|---|
| `/api/entities?project=&type=` | GET | query + X-Caller-* 头 | `EntityRow[]` |
| `/api/signals?project=` | GET | 同上（type 固定 signal） | `EntityRow[]` |
| `/api/metric?name=&project=` | GET | 同上 | `{name, project, count}` |
| `/api/metrics` | GET | – | `{metrics: [...]}` |
| `/connect/blindspots` | GET | – | `{blind_spots: string[]}` |
| `/render?project=` | GET | X-Caller-Role（缺省 PM） | text/html（SSR） |

`EntityRow`（snake_case tag，ledger.go:349）：`id, type, title, status, trust, owner, scope_project, source_system, source_ref, ext(map)`。
信号扩展键：`ext.kind`、`ext.evidence[]`（`{field, source_a, value_a, source_b, value_b}`）。
身份：`X-Caller-User / X-Caller-Role / X-Caller-Projects`（v0 演示头，D5 假设：生产换真实身份源）。

## 三、工具链（真实执行）

- node v22.23.4、pnpm 11.10.0、npm 10.9.9 —— 均可用。

## 四、与既定方向的差异 / 风险

1. dashboardd 无 `/healthz`（只有下游各自的 `/health`）→ 去掉静态托管后 smoke `wait_http /` 会 404，须加 `/healthz`。
2. 前端跨源直连需 CORS：dev 走 Vite proxy（同源，无需 CORS）；分离部署（prod/D 类默认）由 dashboardd 加 CORS 中间件，origin 可配。
3. `/render` 若经 iframe 嵌入，无法带 X-Caller-* 头 → 用 fetch+srcdoc 注入（或 query project + 缺省 PM 角色）。
4. 旧 `web/` 目录仅 smoke.sh 与 docs/automation-context.md 引用，无 Go 代码外引用（grep 证实）。
