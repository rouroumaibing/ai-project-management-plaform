# FastMCP 切换：执行方案（2026-12-06）

> 依据：`probes/exploration-fastmcp.md`（事实源）、`probes/gap-analysis-fastmcp.md`（裁决）。
> 完成判据：`mcp/aipmp` 成为 Python FastMCP 工程，三个只读工具经平台 HTTP 网关取数，四道 gate 全绿，Go 语义层与权限纪律不变。

## 0. 判据与对照基准

| 判据 | 断言来源 | 验证手段 |
|---|---|---|
| 三个工具名与 IO 字段保持 v0 契约 | `docs/design/modules/m6-mcp.md` §5、`docs/api.md` | Python pytest 断言 list_tools + 返回结构 |
| 工具结果 = 语义层同参结果 | 原 e2e 三方一致 gate | Python pytest 用 MockTransport 断言请求参数与响应映射 |
| 越权零可见、伪造头无效 | `AGENTS.md` 规则 3；探针 #6 | Go e2e 保留权限断言；Python pytest 断言只透传 Bearer |
| `untrusted.title=true`、freshness 字段存在 | `m6-mcp.md` 取舍 3 | pytest 断言 |
| 写工具默认关闭 | `m6-mcp.md` 取舍 2 | 源码常量 + pytest 断言工具列表不含写工具 |
| 凭证不上库 | plan.md gate #7 | `.gitignore` 断言 + `git ls-files` |
| 四道 gate 全绿 | `AGENTS.md` 规则 6 | `make verify/smoke/fe-verify/smoke-fe` + `make mcp-verify` |

## 1. 步骤树（每步自带验收）

1. **建 Python 工程骨架**：`pyproject.toml` + `uv.lock` + `.env.example` + `.gitignore` 扩展。验收：`uv sync` 可复现，`uv run python -c "import fastmcp, httpx"` 成功。
2. **实现 `server.py`**：工厂 `create_server(platform)`；`load_env`；whoami 启动校验；三个 `@mcp.tool`；`annotate` 标注；写工具开关。验收：`python -m py_compile` + pytest 内存回环调用三工具成功。
3. **pytest 契约测试**：MockTransport 断言请求路径/headers/query、响应映射、untrusted/freshness、无写工具、无凭证 fail-fast。验收：`make mcp-verify` 通过。
4. **Go 侧收口**：`git rm mcp/aipmp/mcpserver/`；`internal/e2e` 去掉 MCP 段与 import，改 HTTP 契约断言。验收：`make verify` 通过。
5. **文档与 gate 同步**：Makefile 加 `mcp-install/mcp-verify`；README、`docs/api.md`、`docs/automation-context.md` 改路径与运行方式；`.gitignore` 加 Python 产物。验收：全仓 grep 无失效路径。
6. **全量验证 + 九对账**：四道 gate + Python gate；断言强度核对；工作区干净（除预期改动）。

## 2. 运行前提

- PG `ledger-db` 运行中（本轮实测 Up）。
- 平台服务：`dashboardd` 默认 `http://127.0.0.1:8086`；whoami 走同网关 `/auth/whoami`（POST，与 `internal/auth/client.go` 一致）。
- dev token 来自 `fixtures/auth-users.json`，仅本地冒烟。
- Python ≥3.11、uv；依赖锁文件 `uv.lock` 入库。

## 3. 接口与参数来源

| MCP 工具 | 平台请求 | 参数来源 |
|---|---|---|
| `aggregate_metric(name, project)` | `GET /api/metric?name=&project=` | 工具签名 = `docs/api.md` §GET /api/metric |
| `get_entities(project, type="")` | `GET /api/entities?project=&type=` | 同上 |
| `get_signals(project)` | `GET /api/signals?project=` | 同上（type 固定 signal） |
| 启动校验 | `POST /auth/whoami` + Bearer | `internal/auth/client.go` AuthenticateRemote |

所有请求仅带 `Authorization: Bearer <token>`；**不构造 `X-Caller-*`**。

## 4. 已采用的默认假设（D 类，不阻塞）

1. 工具名与核心 IO 字段保持旧契约；
2. 默认 stdio，可选 HTTP transport；
3. 日志走 stderr，stdout 只走 MCP 协议；
4. `WRITE_TOOLS_ENABLED=false`；
5. 依赖用 `pyproject.toml` + `uv.lock`，`httpx` 显式声明；
6. freshness 默认 `unknown`，可由 `AIPM_FRESHNESS` 覆盖。

## 5. 待确认项

无阻塞项。非阻塞后续决策：生产 Python 运行时形态、FastMCP Gateway 托管、`.env` 的 secret 挂载方式。

## 6. 状态机与资源闭环

`starting(读 .env → whoami) → ready(注册工具) → serving(stdio) → stopped`。
资源：一个 `httpx.AsyncClient` 进程级复用，退出时 `aclose()`；无状态、无常驻连接泄漏。

## 7. 端到端判据

从仓库根 `uv run --project mcp/aipmp python mcp/aipmp/server.py` 启动后，外部 MCP 客户端调 `aggregate_metric`，结果与 `curl /api/metric` 同参一致；`pytest` 覆盖映射与标注；四道 Go gate + `mcp-verify` 全绿。
