# DDR-007：阶段差全量实现（安全开关默认关闭）

- **状态**：accepted
- **supersede**：DDR-005「孵化期六项阶段差不补实现」的暂缓口径；**不改写 DDR-005 正文**，它以历史裁决保留。
- **偏离的设计**：`docs/design/modules/m1`–`m7` 的 as-designed 能力（SPI 四问、freshness、信号 triage/freeze、真实触达审批、Spec 注册表/缓存、完整 UI、ext 注册表、CLI/部署形态）此前只实现子集；本单裁决全量开放能力，但保持安全 gate 默认关闭。

## 为什么这样裁决

用户的「愿景所需模块全部开放完成」不是要求放宽安全边界。跨领域共识是 **部署 ≠ 发布**：能力要先可运行、可测试、可审计，生产开放由显式开关和真人事实决定。故：实现全量能力，默认仍是影子/只读/默认拒绝；不把 fixture 指标当成真实试点结论。

## 落地清单（as-built）

| 项 | 落点 | 关键证据 |
|---|---|---|
| ext schema 注册、类型校验、关系模型 | `internal/ledger/full.go`、`005_full_capabilities.sql` | `TestFullCapabilities_ExtSchemaAndRelations` |
| 补齐建议按 owner 聚合 + 周上限 | `internal/ledger/full.go` | `TestFullCapabilities_SuggestionsCapped` |
| provenance 字段冲突信号 | `internal/signal/signal.go` | `TestProvenanceConflictSignal` |
| 用户组 ABAC / 结果 freshness | `internal/semantic/`、`cmd/dashboardd/` | `TestQuery_GroupScopeAndFreshness` |
| 信号 `new → triaged → confirmed/dismissed`、`stale_frozen` 冻结与恢复 | `internal/signal/signal.go`、`cmd/signald/`、`/signal/*` | `TestSignalStateMachine_TriageFreezeResume`、`TestStalenessFreezesExistingSignal`；冒烟已验证网关路径 |
| 审批 / 效果意图 / 撤回 / 更正 / 静默 / 升级链 / 可行动率 | `internal/action/full.go` | `TestApprovalGate_DefaultDeny`、`TestRealTouchApprovalAndEffect`、`TestSnoozeEscalateAndActionableRate` |
| connector 四问 / 游标 / 身份裁决 / 邮件 metadata fail-closed | `internal/connector/` | `TestFullSourceAndCursor`、`TestResolveIdentityConflict`、`TestMailMetadataFailClosed` |
| RegisterSpec / SetDefaultSpec / 渲染缓存键 | `internal/spec/registry.go` | `TestRegistry_DefaultSwitchAndCacheScope` |
| UI 七页 / 列表轮询 / untrusted 字段标记 / 信号与动作操作 | `frontend/src/` | `npm run build` + `scripts/smoke-fe.sh` |
| 查询 CLI | `cmd/aipmctl/` | `make cli-verify`、冒烟与 curl 同参一致 |
| 渗透对抗 / egress deny | `internal/action/penetration_test.go`、`internal/egress/` | `TestPenetration_*`、`TestEgressDeny_*`；`verify-gates` #1/#5 |
| 生产形态配置校验 | `internal/deploy/`、`cmd/deploycheck/`、`deploy/*.env.example` | `make deploy-check`；profile=production 缺 IdP/对象锁直接 fail-fast |

## 安全默认（不得被本单曲解）

- 真实触达：`AIPM_REAL_TOUCH` 未显式开启 ⇒ `PlanReal` / `DispatchApproved` 拒绝；L2/L3 必须审批。
- 邮件 connector：`AIPM_MAIL_METADATA` 未显式开启、允许域为空或个人域 ⇒ fail-closed。
- 渲染缓存：键含 spec 内容、user/role/projects/groups、30 秒 freshness bucket；不跨 scope 复用。
- 用户组：只接受可信网关注入的 `X-Caller-Groups`；前端/connector 自报无效。
- 云侧 MCP：egress 默认拒绝策略已实现；真实出口清单与云侧开放仍受 DDR-004 / 待输入 #8 约束。

## 残余未决

- 待输入 #6/#7/#8 的真实事实与生产凭据仍需人工提供（DDR-004）。
- EVM（SPI/CPI）派生指标仍是阶段差：本单解决「已承诺能力缺口」，不凭空造试点数据（DDR-005）。
- 生产对象锁、IdP、Python 运行时、Gateway 只落地配置形状与 fail-fast，不代表已完成生产部署（DDR-006）。

## 证据入口

`scripts/verify-gates.sh`、`make verify && make smoke && make fe-verify`、`make mcp-verify && make smoke-mcp`、`make cli-verify && make fixtures-check`、`make deploy-check`。
