#!/usr/bin/env bash
# 端到端冒烟（真实进程）：connectord → signald → actiond → semanticd → dashboardd
# 前提：make db-up 已启动 PG。断言失败立即退出。
set -euo pipefail
cd "$(dirname "$0")/.."

# 本地缺省（infra 层；与 Makefile 一致）
export LEDGER_DSN="${LEDGER_DSN:-postgres://postgres:postgres@127.0.0.1:5433/ledger}"
export LEDGER_APP_DSN="${LEDGER_APP_DSN:-postgres://ledger_app:app_local_dev@127.0.0.1:5433/ledger}"

BIN=/tmp/aipm-smoke
mkdir -p "$BIN"
go build -o "$BIN/" ./cmd/... 2>&1

echo "== 启动服务 =="
"$BIN/connectord" -addr=:18081 -fixtures=fixtures/project-alpha -identities=fixtures/project-alpha/identities.json &
"$BIN/semanticd" -addr=:18082 &
"$BIN/signald" -addr=:18083 &
"$BIN/actiond" -addr=:18084 &
"$BIN/dashboardd" -addr=:18086 -semantic=http://127.0.0.1:18082 -connector=http://127.0.0.1:18081 &
PIDS=($!)
trap 'kill "${PIDS[@]}" 2>/dev/null || true' EXIT

wait_http() {
  for _ in $(seq 1 20); do
    curl -sf "$1" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  echo "FAIL: $1 不可达" >&2; exit 1
}
wait_http http://127.0.0.1:18081/health
wait_http http://127.0.0.1:18082/health
wait_http http://127.0.0.1:18083/health
wait_http http://127.0.0.1:18084/health
wait_http http://127.0.0.1:18086/healthz

# 前后端分离断言：dashboardd 不再托管静态文件（首页必须 404）
if curl -sf http://127.0.0.1:18086/ >/dev/null 2>&1; then
  echo "FAIL: dashboardd 仍在响应静态首页（应已移除托管）"; exit 1
fi
echo "OK: dashboardd 已纯网关化（/ → 404，/healthz → 200）"

echo "== connector 同步 =="
SYNC=$(curl -sf -X POST http://127.0.0.1:18081/sync)
echo "$SYNC"
echo "$SYNC" | grep -q '"tracker"' && echo "$SYNC" | grep -q '"sheet"' || { echo "FAIL: 同步缺少来源"; exit 1; }

echo "== 盲区横幅数据 =="
curl -sf http://127.0.0.1:18086/connect/blindspots

echo "== 信号扫描 =="
curl -sf -X POST "http://127.0.0.1:18083/api/scan?project=project-alpha"
echo
curl -sf -X POST "http://127.0.0.1:18083/api/staleness?project=project-alpha" -d '["sheet:stale"]'
echo

echo "== 规则评估 + 影子触达 =="
curl -sf -X POST "http://127.0.0.1:18084/api/evaluate?project=project-alpha"
echo
curl -sf -X POST "http://127.0.0.1:18084/api/dispatch?project=project-alpha&source=loop" | head -c 400
echo

echo "== 语义层断言（指标与信号）=="
METRIC=$(curl -sf "http://127.0.0.1:18086/api/metric?name=risks_open_s0s1&project=project-alpha" \
  -H 'X-Caller-User: u-zhangsan' -H 'X-Caller-Role: pm' -H 'X-Caller-Projects: project-alpha')
echo "$METRIC"
echo "$METRIC" | grep -q '"count":2' || { echo "FAIL: 指标计数应为 2"; exit 1; }

SIGNALS=$(curl -sf "http://127.0.0.1:18086/api/signals?project=project-alpha" \
  -H 'X-Caller-User: u-zhangsan' -H 'X-Caller-Role: pm' -H 'X-Caller-Projects: project-alpha')
echo "$SIGNALS" | grep -q 'contradiction' || { echo "FAIL: 信号缺失矛盾类型"; exit 1; }

echo "== 越权断言（公司级不裁员个人任务层）=="
EXECROWS=$(curl -sf "http://127.0.0.1:18086/api/entities?project=project-alpha" \
  -H 'X-Caller-User: u-exec' -H 'X-Caller-Role: exec')
echo "$EXECROWS" | grep -q '"type":"task"' && { echo "FAIL: exec 不应看到任务层"; exit 1; }
echo "$EXECROWS" | grep -q '"owner":"masked"' || { echo "FAIL: exec 视图未遮蔽 owner"; exit 1; }

echo "== 看板渲染（带 PM 身份 = 前端真实路径）=="
RENDER=$(curl -sf http://127.0.0.1:18086/render \
  -H 'X-Caller-User: u-zhangsan' -H 'X-Caller-Role: pm' -H 'X-Caller-Projects: project-alpha')
echo "$RENDER" | grep -q '全部信号' || { echo "FAIL: 看板缺信号组件"; exit 1; }
echo "$RENDER" | grep -q '<h1>项目 Alpha 迭代风险总览</h1>' || { echo "FAIL: 看板未加载 specs/ 中的 Spec（仍在用内置示例）"; exit 1; }
echo "$RENDER" | grep -q "class='num'>2<" || { echo "FAIL: 带白名单 PM 看板指标应为 2"; exit 1; }

echo "== 看板渲染（无身份 = 最小权限 PM，零可见）=="
RENDER_NO_ID=$(curl -sf http://127.0.0.1:18086/render)
echo "$RENDER_NO_ID" | grep -q "class='num'>0<" || { echo "FAIL: 无白名单 PM 看板指标应为 0"; exit 1; }

echo
echo "SMOKE OK —— 全链路通过"
