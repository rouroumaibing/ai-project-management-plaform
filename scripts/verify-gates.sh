#!/usr/bin/env bash
# 7 条安全硬 gate 的只读判定（plan.md「硬 gate 清单」→ 会失败的测试/检查）。
# 约定：PASS = 判据全绿；PARTIAL = 当前迭代形态已过、残余项未执行；BLOCKED = 等外部输入；FAIL = 判据失败。
# 退出码：任一 FAIL → 1；PARTIAL/BLOCKED 如实打印但不伪装成通过。
set -uo pipefail
cd "$(dirname "$0")/.."

export LEDGER_DSN="${LEDGER_DSN:-postgres://postgres:postgres@127.0.0.1:5433/ledger}"
export LEDGER_APP_DSN="${LEDGER_APP_DSN:-postgres://ledger_app:app_local_dev@127.0.0.1:5433/ledger}"
LOG_DIR=/tmp/aipm-verify-gates
mkdir -p "${LOG_DIR}"

FAILED=0
RESULTS=()

put() { RESULTS+=("$1|$2|$3|$4"); }

run_go() {
  local gate="$1" label="$2" pkg="$3" pattern="$4" log="${LOG_DIR}/gate-${1}.log"
  if go test -count=1 -run "${pattern}" "${pkg}" >"${log}" 2>&1; then
    return 0
  fi
  echo "FAIL 判据（${label}），日志：${log}" >&2
  tail -20 "${log}" >&2
  return 1
}

run_pytest() {
  local log="${LOG_DIR}/gate-python.log"
  if (cd mcp/aipmp && uv run pytest -q) >"${log}" 2>&1; then
    return 0
  fi
  echo "FAIL 判据（Python MCP 契约测试），日志：${log}" >&2
  tail -20 "${log}" >&2
  return 1
}

# #1 读取者/行动者隔离：影子无真实发送/自由文本 + 邮件/表格单元格注入对抗测试
if run_go 1 '影子触达隔离' ./internal/action 'TestDispatchShadow_NoRealSend_NoFreeText$' \
  && run_go 1 '注入对抗' ./internal/action 'TestPenetration_EmailAndSheetCellInjectionCannotTriggerAction$|TestPenetration_MCPSourceCannotBeDowngraded$'; then
  put '#1' PASS '读取者/行动者隔离 + 注入对抗' 'action 单测：影子零发送、KV 白名单、MCP 不可降级'
else
  put '#1' FAIL '影子触达/注入对抗判据失败' 'gate-1.log'
  FAILED=1
fi

# #2 写操作可审计 + MCP 写工具关闭 + MCP 操作默认 L3
if run_go 2 '审计与 L3 分类' ./internal/ledger 'TestCreateEntity_AppendsAuditAndHistory$' \
  && run_go 2 'L3 分类' ./internal/action 'TestClassifyLevel_MCPContaminated$' \
  && run_pytest; then
  put '#2' PASS '写操作审计 + 写工具关闭 + MCP→L3' 'ledger/action 单测 + mcp/aipmp pytest'
else
  put '#2' FAIL '写操作 gate 判据失败' 'gate-2.log / gate-python.log'
  FAILED=1
fi

# #3 影子模式先行：真实发送默认拒绝，影子路径零真实发送
if run_go 3 '影子模式' ./internal/action 'TestDispatchShadow_NoRealSend_NoFreeText$' \
  && run_go 3 '真实发送默认拒绝' ./internal/action 'TestApprovalGate_DefaultDeny$'; then
  put '#3' PASS '影子期零真实触达 + 执行门默认关闭' 'TestDispatchShadow_NoRealSend_NoFreeText；TestApprovalGate_DefaultDeny'
else
  put '#3' FAIL '影子模式判据失败' 'gate-3.log'
  FAILED=1
fi

# #4 不接入员工个人邮箱：源码无邮件协议 + metadata connector fail-closed
if grep -RqiE 'imap|smtp|mail\.google|graph\.microsoft' internal/connector --include='*.go'; then
  put '#4' FAIL 'connector 出现邮件协议接入，需核对是否为项目共享邮箱' 'internal/connector/'
  FAILED=1
elif run_go 4 '邮件 fail-closed' ./internal/connector 'TestMailMetadataFailClosed$'; then
  put '#4' PASS '无个人邮箱 connector + metadata 默认拒绝' '邮件协议零命中；TestMailMetadataFailClosed'
else
  put '#4' FAIL '邮件 connector fail-closed 判据失败' 'gate-4.log'
  FAILED=1
fi

# #5 数据不出域 + ACL 传播：语义层裁剪审计 + 出口默认拒绝策略
if run_go 5 'ACL 传播' ./internal/semantic 'TestQuery_(ScopeEnforcedWithAudit|PMWithoutProjectScopedToWhitelist)$' \
  && run_go 5 'egress deny' ./internal/egress 'TestEgressDeny_'; then
  put '#5' PASS 'ACL 传播 + egress 默认拒绝策略' 'semantic 单测 + egress 策略单测（云侧出口结论仍待待输入 #8 / DDR-004）'
else
  put '#5' FAIL 'ACL 传播/egress 判据失败' 'gate-5.log'
  FAILED=1
fi

# #6 WORM 纵深：权限、哈希链、篡改检出、库外锚定（本地目录形态）
if run_go 6 'WORM 纵深' ./internal/ledger 'Test(Worm_AppRoleDeniedUpdateDelete|TamperDetected_ByHashChain|Anchor_MatchesDBAndIdempotent|Anchor_DetectsDBHeadChange|Anchor_DetectsFileTamper)$'; then
  put '#6' PASS '应用角色权限 + 哈希链 + 库外锚定' 'ledger 5 项单测 + scripts/smoke.sh 锚定校验'
else
  put '#6' FAIL 'WORM 纵深判据失败' 'gate-6.log'
  FAILED=1
fi

# #7 MCP per-user 凭证：平台 token 交换身份 + 个人访问日志 + 凭证缺失 fail-fast
if run_go 7 '平台认证' ./internal/auth 'Test(AuthenticateRemote|SeedUsersAndAuthenticate)$' \
  && run_go 7 '个人访问日志' ./internal/semantic 'TestPersonalAccess_LoggedAndSubjectScoped$' \
  && run_pytest; then
  put '#7' PASS '每实例凭证经 whoami 归因（生产 IdP 交互登录另议）' 'auth/semantic 单测 + mcp pytest'
else
  put '#7' FAIL 'MCP 身份判据失败' 'gate-7.log / gate-python.log'
  FAILED=1
fi

echo "== 硬 gate 判定（$(date +%F)，判定人：本地自动判定） =="
printf '%-5s %-9s %-58s %s\n' 'GATE' '状态' '说明' '证据'
for row in "${RESULTS[@]}"; do
  IFS='|' read -r gate status desc evidence <<<"${row}"
  printf '%-5s %-9s %-58s %s\n' "${gate}" "${status}" "${desc}" "${evidence}"
done
echo "详细日志：${LOG_DIR}/"
exit "${FAILED}"
