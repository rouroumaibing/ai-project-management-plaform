# FastMCP 切换：真实探索记录（2026-12-06）

> 目标：把 `mcp/aipmp` 从 Go SDK 换成 Python FastMCP（用户裁决），HTTP 薄接入平台 `/api/*`，Go 核心不动。
> 本文件是后续实现的唯一事实来源；原始数据见 `/tmp/aipm-probe-http.log`（本轮探针输出）。

## 1. 环境与版本（真实执行结果）

| 项 | 实测值 | 命令 |
|---|---|---|
| Python | 3.13.12 | `python3 --version` |
| uv | 0.11.26 | `uv --version` |
| FastMCP | 4.2.7 | `importlib.metadata.version("fastmcp")` |
| httpx | **未随包安装** | `import httpx` → ModuleNotFoundError |
| Go（对照） | 1.27.1 | `go version` |

探针用隔离 venv：`uv venv /tmp/fastmcp-probe && uv pip install --python /tmp/fastmcp-probe/bin/python fastmcp`。

## 2. 请求与响应对照（平台 HTTP，原文摘录）

前提：PG 已 up；`connectord:18081`、`semanticd:18082`、`authd:18087`、`dashboardd:18086` 真实进程；token `dev-token-pm-zhangsan-2026`。

| # | 请求 | 实际响应（原文） |
|---|---|---|
| 1 | `GET /auth/whoami` + Bearer | `200` `{"user":"u-zhangsan","role":"pm","projects":["project-alpha"]}` |
| 2 | `GET /api/entities?project=project-alpha` + Bearer | `200`，数组；单行形如 `{"id":"…","type":"requirement","title":"登录模块重构","status":"in_progress","trust":"confirmed","owner":"u-zhangsan","scope_project":"project-alpha","source_system":"tracker","source_ref":"REQ-101","ext":{"iteration":"I1","target_date":"2026-12-20"}}` |
| 3 | `GET /api/metric?name=risks_open_s0s1&project=project-alpha` + Bearer | `200` `{"count":2,"name":"risks_open_s0s1","project":"project-alpha"}` |
| 4 | `GET /api/metrics` + Bearer | `200` `{"metrics":["risks_open_s0s1"]}` |
| 5 | `GET /api/entities?project=project-alpha` 无 token | `401` `unauthorized: bearer token required` |
| 6 | `GET /api/metric?…` + Bearer + 伪造 `X-Caller-Role: exec` / `X-Caller-User: forged` | `200` 且 `count=2`（伪造头被网关 strip，PM 白名单仍生效） |

## 3. FastMCP 4.2.7 实测行为

最小 server（`@mcp.tool def greet(name: str, count: int = 1) -> str`）经 `Client(mcp)` 内存回环调用，实际输出：

- `list_tools()` → `input_schema = {"type":"object","additionalProperties":False,"properties":{"name":{"type":"string"},"count":{"default":1,"type":"integer"}},"required":["name"]}`：**schema 由类型注解自动生成**，无需手写 JSON Schema。
- 工具 docstring 成为 `description`。
- `call_tool` → `CallToolResult(..., structured_content={'result': 'Hello, Ford x2!'}, is_error=False)`：返回值被包成 `{"result": ...}`。
- `fastmcp.run()` 默认 stdio（官方 quickstart 原文：`python my_server.py` 即 stdio；HTTP 用 `fastmcp run ... --transport http`）。

## 4. 与旧 Go 实现/文档的差异（必须显式处理）

| 差异 | 影响 | 处理 |
|---|---|---|
| HTTP 实体顶层有 `title`，旧 Go `annotateRows` 只把 `r.Ext` 放进 `fields` | Python 侧若照抄会丢标题且无法标注 | 输出保留 `title`，并在 `untrusted` 中显式置 `true` |
| `/api/metric` 返回 `{count,name,project}`，旧 Go `AggregateOut` 是 `{metric,project,count,freshness}` | 工具返回契约会漂移 | Python 侧映射为旧字段名，保持 `docs/api.md` 契约不变 |
| 网关 strip 伪造头、靠 Bearer 归因 | Python 侧不得自行构造 `X-Caller-*` | 只透传 `Authorization: Bearer`，whoami 用于启动期校验身份 |
| `httpx` 不在 FastMCP 依赖树 | 直接 `import httpx` 会失败 | `pyproject.toml` 显式声明 `httpx`，锁文件入库 |
| stdio 下 stdout 是协议通道 | 日志写 stdout 会污染协议 | 所有日志走 stderr |

## 5. 隐含前提清单

1. PG 容器 `ledger-db` 运行中（本轮实测 Up）。
2. 平台服务已启动；Python MCP 只依赖 `dashboardd` 网关地址（默认 `http://127.0.0.1:8086`），不直连 semanticd。
3. 凭证文件 `mcp/aipmp/.env`（gitignore）提供 `AIPM_MCP_TOKEN`；模板 `.env.example` 入库。
4. 工具名与参数保持 v0 三个只读工具：`aggregate_metric` / `get_entities` / `get_signals`。
5. 写工具开关默认关闭（沿用 `writeToolsEnabled=false` 的安全约束）。
