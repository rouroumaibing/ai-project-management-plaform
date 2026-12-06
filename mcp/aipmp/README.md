# aipmp — MCP server（Python / FastMCP）

AI 原生项目管理平台的外部 Agent 唯一出口。平台零内嵌 LLM（DEC-6），工具只做 MCP 协议适配；
权限裁剪、口径一致与访问审计留在 Go 语义层，本进程仅经 dashboardd 网关 `/api/*` 取数。

## 运行

```bash
# 从仓库根，首次安装依赖
uv sync --project mcp/aipmp

cp mcp/aipmp/.env.example mcp/aipmp/.env   # 填入个人 token
uv run --project mcp/aipmp python mcp/aipmp/server.py
```

默认 stdio；`--transport http --host 127.0.0.1 --port 8000` 可切换 HTTP 传输（FastMCP 原生能力）。
启动时以 `.env` 凭证 `POST /auth/whoami` 校验身份；凭证错误立即退出。日志写 stderr，stdout 只走 MCP 协议。

## 工具（v0 只读）

| 工具 | 参数 | 平台端点 |
|---|---|---|
| `aggregate_metric` | `name`, `project` | `GET /api/metric` |
| `get_entities` | `project`, `type=""` | `GET /api/entities` |
| `get_signals` | `project` | `GET /api/signals` |

写工具注册位由 `WRITE_TOOLS_ENABLED` 控制，默认关闭（需出口合规确认 + L3 审批纪律）。
返回字段带 `untrusted`（title/自由文本 = true）与 `freshness`；越权由语义层返回空结果 + 审计，本层不返回错误细节。

## 配置（`.env`，不入库）

| 变量 | 默认值 | 说明 |
|---|---|---|
| `AIPM_MCP_TOKEN` | 必填 | 实例个人 token；一份 `.env` = 一个身份，禁止共享 |
| `AIPM_GATEWAY_URL` | `http://127.0.0.1:8086` | dashboardd 网关 |
| `AIPM_AUTH_URL` | 同网关 | whoami 地址 |
| `AIPM_FRESHNESS` | `unknown` | 数据新鲜度描述 |
| `WRITE_TOOLS_ENABLED` | `false` | 写工具开关 |

## 验证

```bash
make mcp-verify      # ruff check + pytest
```

契约测试用 `httpx.MockTransport` 断言请求参数、Bearer 透传、无伪造 `X-Caller-*` 头与字段标注；
真实平台 HTTP 契约见 `probes/exploration-fastmcp.md`。
