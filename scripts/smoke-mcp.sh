#!/usr/bin/env bash
# MCP（FastMCP/Python）真实链路冒烟：平台网关 → stdio MCP → 工具结果与 curl 同参一致。
# 前提：make db-up 已启动 PG；uv 可用（依赖锁 mcp/aipmp/uv.lock）。
set -euo pipefail
set +m  # 关闭作业控制通知，避免 trap 清理服务时打印 Terminated 噪音
cd "$(dirname "$0")/.."

export LEDGER_DSN="${LEDGER_DSN:-postgres://postgres:postgres@127.0.0.1:5433/ledger}"
export LEDGER_APP_DSN="${LEDGER_APP_DSN:-postgres://ledger_app:app_local_dev@127.0.0.1:5433/ledger}"
TOKEN='dev-token-pm-zhangsan-2026'
BIN=/tmp/aipm-smoke-mcp
ENV_FILE=mcp/aipmp/.env
mkdir -p "$BIN"
go build -o "$BIN/" ./cmd/... >/dev/null

PIDS=()
"$BIN/connectord" -addr=:18081 -fixtures=fixtures/project-alpha -identities=fixtures/project-alpha/identities.json >/tmp/smoke-mcp-connector.log 2>&1 & PIDS+=($!)
"$BIN/semanticd" -addr=:18082 >/tmp/smoke-mcp-semanticd.log 2>&1 & PIDS+=($!)
"$BIN/signald" -addr=:18083 >/tmp/smoke-mcp-signald.log 2>&1 & PIDS+=($!)
"$BIN/actiond" -addr=:18084 >/tmp/smoke-mcp-actiond.log 2>&1 & PIDS+=($!)
"$BIN/authd" -addr=:18087 -users=fixtures/auth-users.json >/tmp/smoke-mcp-authd.log 2>&1 & PIDS+=($!)
"$BIN/dashboardd" -addr=:18086 -semantic=http://127.0.0.1:18082 -connector=http://127.0.0.1:18081 -auth=http://127.0.0.1:18087 >/tmp/smoke-mcp-dashboardd.log 2>&1 & PIDS+=($!)
cleanup() {
  for p in "${PIDS[@]}"; do
    kill "$p" 2>/dev/null || true
    wait "$p" 2>/dev/null || true
  done
  rm -f "$ENV_FILE"
}
trap cleanup EXIT

wait_http() {
  for _ in $(seq 1 30); do
    curl -sf "$1" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  echo "FAIL: $1 不可达" >&2
  exit 1
}
wait_http http://127.0.0.1:18086/healthz

echo "== 基线：curl 同参 =="
BASELINE=$(curl -sf 'http://127.0.0.1:18086/api/metric?name=risks_open_s0s1&project=project-alpha' \
  -H "Authorization: Bearer ${TOKEN}")
echo "$BASELINE"
echo "$BASELINE" | grep -q '"count":2' || { echo "FAIL: 基线 count 应为 2"; exit 1; }

cat > "$ENV_FILE" <<EOF
AIPM_MCP_TOKEN=${TOKEN}
AIPM_GATEWAY_URL=http://127.0.0.1:18086
AIPM_AUTH_URL=http://127.0.0.1:18086
EOF

echo "== MCP stdio 工具调用 =="
RESULT=$(uv run --project mcp/aipmp python - <<'PY' 2>&1
import asyncio
import json
import os

from fastmcp import Client
from fastmcp.client.transports import StdioTransport


async def main() -> None:
    transport = StdioTransport(
        command="uv",
        args=[
            "run", "--project", "mcp/aipmp", "python", "mcp/aipmp/server.py",
            "--env", "mcp/aipmp/.env",
        ],
        cwd=os.getcwd(),
    )
    async with Client(transport) as client:
        tools = sorted(tool.name for tool in await client.list_tools())
        metric = await client.call_tool(
            "aggregate_metric", {"name": "risks_open_s0s1", "project": "project-alpha"}
        )
        print("TOOLS=" + json.dumps(tools, separators=(",", ":")))
        print("METRIC=" + json.dumps(metric.data, separators=(",", ":"), ensure_ascii=False))


asyncio.run(main())
PY
)
echo "$RESULT"

echo "$RESULT" | grep -q 'authenticated as u-zhangsan' || { echo "FAIL: 身份交换失败"; exit 1; }
echo "$RESULT" | grep -q '"aggregate_metric"' || { echo "FAIL: 缺 aggregate_metric"; exit 1; }
echo "$RESULT" | grep -q '"get_entities"' || { echo "FAIL: 缺 get_entities"; exit 1; }
echo "$RESULT" | grep -q '"get_signals"' || { echo "FAIL: 缺 get_signals"; exit 1; }
echo "$RESULT" | grep -q '"count":2' || { echo "FAIL: MCP count 与基线不一致"; exit 1; }
if echo "$RESULT" | grep -q 'submit_update'; then echo "FAIL: v0 不应有写工具"; exit 1; fi
echo "OK: MCP 工具与语义层同参一致、身份归因正确、写工具关闭"
