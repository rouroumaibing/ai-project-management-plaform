#!/usr/bin/env bash
# 前端分离验收冒烟：Vite dev (:5173) 经 proxy → dashboardd 网关 → 下游服务，全链路真实断言。
set -euo pipefail
cd "$(dirname "$0")/.."
export LEDGER_DSN="${LEDGER_DSN:-postgres://postgres:postgres@127.0.0.1:5433/ledger}"
export LEDGER_APP_DSN="${LEDGER_APP_DSN:-postgres://ledger_app:app_local_dev@127.0.0.1:5433/ledger}"
TOKEN_PM='dev-token-pm-zhangsan-2026'

BIN=/tmp/aipm-fe
mkdir -p "$BIN"
go build -o "$BIN/" ./cmd/... 2>&1

PIDS=()
"$BIN/connectord" -addr=:18081 -fixtures=fixtures/project-alpha -identities=fixtures/project-alpha/identities.json & PIDS+=($!)
"$BIN/semanticd" -addr=:18082 & PIDS+=($!)
"$BIN/signald" -addr=:18083 & PIDS+=($!)
"$BIN/actiond" -addr=:18084 & PIDS+=($!)
"$BIN/authd" -addr=:18087 -users=fixtures/auth-users.json & PIDS+=($!)
"$BIN/dashboardd" -addr=:18086 -semantic=http://127.0.0.1:18082 -connector=http://127.0.0.1:18081 -signal=http://127.0.0.1:18083 -action=http://127.0.0.1:18084 -auth=http://127.0.0.1:18087 & PIDS+=($!)
trap 'for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null || true; done; [ -n "${VITE_PID:-}" ] && kill "$VITE_PID" 2>/dev/null || true' EXIT

for i in $(seq 1 20); do curl -sf http://127.0.0.1:18086/healthz >/dev/null 2>&1 && break; sleep 0.5; done
curl -sf http://127.0.0.1:18086/healthz >/dev/null || { echo "FAIL: 网关未就绪"; exit 1; }

# 网关用隔离端口 18086；Vite proxy 目标经 AIPM_GATEWAY 注入（dev 缺省 8086，见 vite.config.ts）
export AIPM_GATEWAY=http://127.0.0.1:18086
(cd frontend && ./node_modules/.bin/vite --port 5173 --strictPort >/tmp/vite-dev.log 2>&1) &
VITE_PID=$!
for i in $(seq 1 40); do curl -sf http://127.0.0.1:5173/ >/dev/null 2>&1 && break; sleep 0.5; done
curl -sf http://127.0.0.1:5173/ >/dev/null || { echo "FAIL: Vite dev 未就绪"; cat /tmp/vite-dev.log; exit 1; }

echo "== 1. Vite 首页 =="
curl -sf http://127.0.0.1:5173/ | grep -q 'id="app"' || { echo "FAIL: 首页缺挂载点"; exit 1; }
echo "OK: SPA 首页可服务"

echo "== 1b. proxy → 账号密码登录（前端无 token）=="
COOKIE_JAR=$(mktemp)
L=$(curl -sf -c "$COOKIE_JAR" -X POST http://127.0.0.1:5173/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"user_id":"u-zhangsan","password":"dev-password-2026"}')
echo "$L" | grep -q '"user":"u-zhangsan"' || { echo "FAIL: Vite proxy 登录失败"; exit 1; }
curl -sf -b "$COOKIE_JAR" http://127.0.0.1:5173/auth/session | grep -q '"user":"u-zhangsan"' || { echo "FAIL: Vite proxy 会话校验失败"; exit 1; }
rm -f "$COOKIE_JAR"
echo "OK: 登录页所需 proxy 链路可用"

echo "== 2. proxy → /auth/whoami =="
W=$(curl -sf http://127.0.0.1:5173/auth/whoami -H "Authorization: Bearer $TOKEN_PM")
echo "$W" | grep -q '"user":"u-zhangsan"' || { echo "FAIL: whoami 经 proxy 失败"; exit 1; }

echo "== 3. proxy → /api/metric =="
M=$(curl -sf http://127.0.0.1:5173/api/metric?name=risks_open_s0s1\&project=project-alpha -H "Authorization: Bearer $TOKEN_PM")
echo "$M"; echo "$M" | grep -q '"count":2' || { echo "FAIL: 指标计数应为 2"; exit 1; }

echo "== 4. proxy → /connect/blindspots =="
curl -sf http://127.0.0.1:5173/connect/blindspots -H "Authorization: Bearer $TOKEN_PM" | grep -q 'blind_spots' || { echo "FAIL: 盲区接口"; exit 1; }

echo "== 5. proxy → /api/signals =="
S=$(curl -sf http://127.0.0.1:5173/api/signals?project=project-alpha -H "Authorization: Bearer $TOKEN_PM")
echo "$S" | grep -q 'contradiction' || { echo "FAIL: 信号缺失"; exit 1; }

echo "== 5b. proxy → /action 与 /signal（操作层必经网关）=="
curl -sf 'http://127.0.0.1:5173/action/touchpoints?project=project-alpha' -H "Authorization: Bearer $TOKEN_PM" | grep -q 'touchpoints' || { echo "FAIL: /action 未代理"; exit 1; }
curl -sf -X POST 'http://127.0.0.1:5173/signal/resume-stale?project=project-alpha' -H "Authorization: Bearer $TOKEN_PM" -d '["sheet:stale"]' >/dev/null || { echo "FAIL: /signal 未代理"; exit 1; }
echo "OK: /action 与 /signal 经 proxy 可达"

echo "== 6. proxy → /render（SSR，经 fetch+srcdoc 注入渲染结果）=="
R=$(curl -sf http://127.0.0.1:5173/render?project=project-alpha -H "Authorization: Bearer $TOKEN_PM")
echo "$R" | grep -q '全部信号' || { echo "FAIL: 看板渲染缺组件"; exit 1; }

echo "== 7. CORS 预检（独立部署形态）=="
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X OPTIONS http://127.0.0.1:18086/api/metric \
  -H 'Origin: http://localhost:5173' -H 'Access-Control-Request-Method: GET' \
  -H 'Access-Control-Request-Headers: authorization')
[ "$CODE" = "204" ] || { echo "FAIL: 预检应 204，实际 $CODE"; exit 1; }
ALLOWED=$(curl -s -D- -o /dev/null -X OPTIONS http://127.0.0.1:18086/api/metric \
  -H 'Origin: http://localhost:5173' -H 'Access-Control-Request-Method: GET' | grep -i 'access-control-allow-origin')
echo "$ALLOWED" | grep -q 'http://localhost:5173' || { echo "FAIL: 放行 origin 不匹配"; exit 1; }

echo
echo "FE-SPLIT SMOKE OK —— 前后端分离全链路通过"
