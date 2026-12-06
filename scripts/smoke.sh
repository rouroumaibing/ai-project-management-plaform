#!/usr/bin/env bash
# 端到端冒烟（真实进程）：connectord → signald → actiond → authd → semanticd → dashboardd → anchorctl
# 前提：make db-up 已启动 PG。断言失败立即退出。
set -euo pipefail
cd "$(dirname "$0")/.."

# 本地缺省（infra 层；与 Makefile / fixtures 一致，业务代码零写死）
export LEDGER_DSN="${LEDGER_DSN:-postgres://postgres:postgres@127.0.0.1:5433/ledger}"
export LEDGER_APP_DSN="${LEDGER_APP_DSN:-postgres://ledger_app:app_local_dev@127.0.0.1:5433/ledger}"
TOKEN_PM='dev-token-pm-zhangsan-2026'
TOKEN_EXEC='dev-token-exec-2026'
TOKEN_LISI='dev-token-lisi-2026'
TOKEN_NOSCOPE='dev-token-pm-noscope-2026'

BIN=/tmp/aipm-smoke
mkdir -p "$BIN"
go build -o "$BIN/" ./cmd/... 2>&1

echo "== 启动服务 =="
PIDS=()
"$BIN/connectord" -addr=:18081 -fixtures=fixtures/project-alpha -identities=fixtures/project-alpha/identities.json & PIDS+=($!)
"$BIN/semanticd" -addr=:18082 & PIDS+=($!)
"$BIN/signald" -addr=:18083 & PIDS+=($!)
"$BIN/actiond" -addr=:18084 & PIDS+=($!)
"$BIN/authd" -addr=:18087 -users=fixtures/auth-users.json & PIDS+=($!)
"$BIN/dashboardd" -addr=:18086 -semantic=http://127.0.0.1:18082 -connector=http://127.0.0.1:18081 -action=http://127.0.0.1:18084 -signal=http://127.0.0.1:18083 -auth=http://127.0.0.1:18087 & PIDS+=($!)
trap 'for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null || true; done' EXIT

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
wait_http http://127.0.0.1:18087/health
wait_http http://127.0.0.1:18086/healthz

# 前后端分离断言：dashboardd 不再托管静态文件（首页必须 404）
if curl -sf http://127.0.0.1:18086/ >/dev/null 2>&1; then
  echo "FAIL: dashboardd 仍在响应静态首页（应已移除托管）"; exit 1
fi
echo "OK: dashboardd 已纯网关化（/ → 404，/healthz → 200）"

echo "== 平台认证（凭证 → 身份；网关 strip 伪造头）=="
WHO=$(curl -sf http://127.0.0.1:18086/auth/whoami -H "Authorization: Bearer $TOKEN_PM")
echo "$WHO"
echo "$WHO" | grep -q '"user":"u-zhangsan"' || { echo "FAIL: whoami 身份错误"; exit 1; }
CODE=$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18086/api/metric?name=risks_open_s0s1)
[ "$CODE" = 401 ] || { echo "FAIL: 无凭证 API 应 401，实际 $CODE"; exit 1; }
echo "OK: 无凭证 401，身份由平台签发"

echo "== 浏览器会话登录（账号密码 → HttpOnly Cookie，无前端 token）=="
COOKIE_JAR=$(mktemp)
LOGIN_BODY=$(curl -sf -c "$COOKIE_JAR" -X POST http://127.0.0.1:18086/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"user_id":"u-zhangsan","password":"dev-password-2026"}')
echo "$LOGIN_BODY" | grep -q '"user":"u-zhangsan"' || { echo "FAIL: 账号密码登录失败"; exit 1; }
grep -q 'aipm_session' "$COOKIE_JAR" || { echo "FAIL: 未下发会话 Cookie"; exit 1; }
curl -sf -b "$COOKIE_JAR" 'http://127.0.0.1:18086/api/metric?name=risks_open_s0s1&project=project-alpha' | grep -q '"count":2' || { echo "FAIL: Cookie 身份未注入语义层"; exit 1; }
curl -sf -b "$COOKIE_JAR" http://127.0.0.1:18086/auth/session | grep -q '"user":"u-zhangsan"' || { echo "FAIL: 会话校验失败"; exit 1; }
BAD_PW=$(curl -s -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:18086/auth/login \
  -H 'Content-Type: application/json' -d '{"user_id":"u-zhangsan","password":"wrong"}')
[ "$BAD_PW" = 401 ] || { echo "FAIL: 错误口令应 401，实际 $BAD_PW"; exit 1; }
curl -sf -X POST -b "$COOKIE_JAR" http://127.0.0.1:18086/auth/logout >/dev/null
AFTER_LOGOUT=$(curl -s -o /dev/null -w '%{http_code}' -b "$COOKIE_JAR" http://127.0.0.1:18086/auth/session)
[ "$AFTER_LOGOUT" = 401 ] || { echo "FAIL: 退出后会话应失效，实际 $AFTER_LOGOUT"; exit 1; }
rm -f "$COOKIE_JAR"
echo "OK: 登录/Cookie 注入/错误口令拒绝/退出失效全链路通过"

echo "== 默认账号 admin/admin 登录 =="
ADMIN_JAR=$(mktemp)
ADMIN_LOGIN=$(curl -sf -c "$ADMIN_JAR" -X POST http://127.0.0.1:18086/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"user_id":"admin","password":"admin"}')
echo "$ADMIN_LOGIN" | grep -q '"user":"admin"' || { echo "FAIL: 默认账号登录失败"; exit 1; }
curl -sf -b "$ADMIN_JAR" 'http://127.0.0.1:18086/api/metric?name=risks_open_s0s1&project=project-alpha' | grep -q '"count":2' || { echo "FAIL: 默认账号无项目可见性"; exit 1; }
rm -f "$ADMIN_JAR"
echo "OK: 默认账号 admin/admin 可登录并读取项目数据"

echo "== connector 同步 =="
SYNC=$(curl -sf -X POST http://127.0.0.1:18081/sync)
echo "$SYNC"
echo "$SYNC" | grep -q '"tracker"' && echo "$SYNC" | grep -q '"sheet"' || { echo "FAIL: 同步缺少来源"; exit 1; }

echo "== 盲区横幅数据 =="
curl -sf http://127.0.0.1:18086/connect/blindspots -H "Authorization: Bearer $TOKEN_PM"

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
  -H "Authorization: Bearer $TOKEN_PM" -H 'X-Caller-Role: exec' -H 'X-Caller-User: forged')
echo "$METRIC"
echo "$METRIC" | grep -q '"count":2' || { echo "FAIL: 指标计数应为 2 且伪造 header 不生效"; exit 1; }

SIGNALS=$(curl -sf "http://127.0.0.1:18086/api/signals?project=project-alpha" -H "Authorization: Bearer $TOKEN_PM")
echo "$SIGNALS" | grep -q 'contradiction' || { echo "FAIL: 信号缺失矛盾类型"; exit 1; }

echo "== 信号状态机经网关（恢复 → 认领 → 冻结）=="
curl -sf -X POST "http://127.0.0.1:18086/signal/resume-stale?project=project-alpha" \
  -H "Authorization: Bearer $TOKEN_PM" -d '["sheet:stale"]'
echo
SIGNALS2=$(curl -sf "http://127.0.0.1:18086/api/signals?project=project-alpha" -H "Authorization: Bearer $TOKEN_PM")
SIG_ID=$(printf '%s' "$SIGNALS2" | python3 -c 'import json,sys; rows=json.load(sys.stdin); pick=next((r for r in rows if r.get("status") in ("new","triaged") and (r.get("ext") or {}).get("kind") != "staleness"), None); print(pick["id"] if pick else "")')
[ -n "${SIG_ID}" ] || { echo "FAIL: 无可用于分诊的信号"; exit 1; }
curl -sf -X POST "http://127.0.0.1:18086/signal/triage?id=${SIG_ID}" -H "Authorization: Bearer $TOKEN_PM" >/dev/null
curl -sf -X POST "http://127.0.0.1:18086/signal/freeze?id=${SIG_ID}&source=sheet" -H "Authorization: Bearer $TOKEN_PM" >/dev/null
echo "OK: 信号恢复/认领/冻结经网关可用"

echo "== 越权断言（公司级不裁员个人任务层）=="
EXECROWS=$(curl -sf "http://127.0.0.1:18086/api/entities?project=project-alpha" -H "Authorization: Bearer $TOKEN_EXEC")
echo "$EXECROWS" | grep -q '"type":"task"' && { echo "FAIL: exec 不应看到任务层"; exit 1; }
echo "$EXECROWS" | grep -q '"owner":"masked"' || { echo "FAIL: exec 视图未遮蔽 owner"; exit 1; }

echo "== 个人层访问日志（被访问人可查、他人不可查）=="
curl -sf "http://127.0.0.1:18086/api/entities?project=project-alpha&type=task" -H "Authorization: Bearer $TOKEN_PM" >/dev/null
LOG=$(curl -sf "http://127.0.0.1:18086/api/access-log?subject=u-lisi" -H "Authorization: Bearer $TOKEN_LISI")
echo "$LOG" | grep -q '"actor":"u-zhangsan"' || { echo "FAIL: 访问日志缺少 PM 访问记录"; exit 1; }
CODE=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:18086/api/access-log?subject=u-lisi" -H "Authorization: Bearer $TOKEN_EXEC")
[ "$CODE" = 403 ] || { echo "FAIL: 他人查询访问日志应 403，实际 $CODE"; exit 1; }
echo "OK: 访问日志可查性边界成立"

echo "== 看板渲染（带 PM 身份 = 前端真实路径）=="
RENDER=$(curl -sf http://127.0.0.1:18086/render -H "Authorization: Bearer $TOKEN_PM")
echo "$RENDER" | grep -q '全部信号' || { echo "FAIL: 看板缺信号组件"; exit 1; }
echo "$RENDER" | grep -q '<h1>项目 Alpha 迭代风险总览</h1>' || { echo "FAIL: 看板未加载 specs/ 中的 Spec（仍在用内置示例）"; exit 1; }
echo "$RENDER" | grep -q "class='num'>2<" || { echo "FAIL: 带白名单 PM 看板指标应为 2"; exit 1; }

echo "== 看板渲染（PM 但无项目白名单 = 零可见）=="
RENDER_NO_SCOPE=$(curl -sf http://127.0.0.1:18086/render -H "Authorization: Bearer $TOKEN_NOSCOPE")
echo "$RENDER_NO_SCOPE" | grep -q "class='num'>0<" || { echo "FAIL: 无白名单 PM 看板指标应为 0"; exit 1; }

echo "== 新端点：Spec 注册表 / 实体详情 / 字段回放 =="
SPECS=$(curl -sf http://127.0.0.1:18086/api/specs -H "Authorization: Bearer $TOKEN_PM")
echo "$SPECS" | grep -q '"default":"default"' || { echo "FAIL: /api/specs 未返回默认 Spec"; exit 1; }
ENTITY_ID=$(printf '%s' "$SIGNALS" | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
DETAIL=$(curl -sf "http://127.0.0.1:18086/api/entity?id=${ENTITY_ID}&project=project-alpha" -H "Authorization: Bearer $TOKEN_PM")
echo "$DETAIL" | grep -q '"id"' || { echo "FAIL: 实体详情不可用"; exit 1; }
curl -sf "http://127.0.0.1:18086/api/provenance?id=${ENTITY_ID}&project=project-alpha&field=status" \
  -H "Authorization: Bearer $TOKEN_PM" | head -c 200
echo
echo "OK: Spec 元数据 / 实体详情 / 字段回放可用"

echo "== 伪造用户组头不得扩大 PM 可见范围 =="
FORGED=$(curl -sf "http://127.0.0.1:18086/api/entities?project=project-alpha" \
  -H "Authorization: Bearer $TOKEN_NOSCOPE" -H 'X-Caller-Groups: group-alpha')
[ "$FORGED" = "null" ] || [ "$FORGED" = "[]" ] || { echo "FAIL: 伪造组头扩大了可见范围: $FORGED"; exit 1; }
echo "OK: 网关 strip 伪造组头，无白名单 PM 零可见"

echo "== 动作层经网关 + 执行门默认关闭 =="
curl -sf "http://127.0.0.1:18086/action/touchpoints?project=project-alpha" -H "Authorization: Bearer $TOKEN_PM" >/dev/null
curl -sf "http://127.0.0.1:18086/action/effects?project=project-alpha" -H "Authorization: Bearer $TOKEN_PM" >/dev/null
curl -sf "http://127.0.0.1:18086/action/actionable-rate?project=project-alpha" -H "Authorization: Bearer $TOKEN_PM" >/dev/null
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST \
  "http://127.0.0.1:18086/action/plan-real?project=project-alpha&source=tracker" \
  -H "Authorization: Bearer $TOKEN_PM")
[ "$CODE" != 200 ] || { echo "FAIL: 真实触达执行门默认应关闭"; exit 1; }
echo "OK: 动作层只读端点可用，真实计划默认被拒（HTTP ${CODE}）"

echo "== 查询 CLI 与 curl 同参一致 =="
CLI_OUT=$("$BIN/aipmctl" -gateway http://127.0.0.1:18086 -token "$TOKEN_PM" metric risks_open_s0s1 project-alpha)
echo "$CLI_OUT" | grep -q '"count":2' || { echo "FAIL: CLI 与网关契约不一致"; exit 1; }
echo "OK: aipmctl 与 curl 同参返回一致"

echo "== WORM 库外锚定（隔离 database 的干净链）=="
ANCHOR_DIR=/tmp/aipm-smoke-anchors
"$BIN/anchorctl" -database=smoke_anchor -dir="$ANCHOR_DIR" -anchor | head -c 300
echo
"$BIN/anchorctl" -database=smoke_anchor -dir="$ANCHOR_DIR" -verify | grep -q '"OK":true' || { echo "FAIL: 库外锚定校验失败"; exit 1; }
echo "OK: 库外锚定写入与校验通过"

echo
echo "SMOKE OK —— 全链路通过"
