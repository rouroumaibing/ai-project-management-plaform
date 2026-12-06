# 全量落地：跨域研究、真源消解与执行方案（2026-12-06）

> 输入：① 需裁决项（DDR-004/006）；② 待输入 #6/#7/#8；③ 只读审计新发现的 5 项承诺；④ 已登记阶段差（DDR-005）。
> 新指令：用户要求「愿景所需模块全部开放完成」，**supersede DDR-005 的孵化期暂缓口径**（新开 DDR-007，不改旧单正文）。
> 方法：跨域研究 → 真源消解 → A/B/C/D 分流 → 最小可判定闭环 → 批量实现。
> 跨域证据：`probes/` 本轮 domain_search 综述（安全工程 / HITL / SRE / RBAC-ABAC / 策略冲突 / 渐进交付）。

## 0. 跨域共识（收敛成四条实施约束）

1. **默认拒绝 + 执行门**：外部输入一律 `trusted=false`；不可逆/高影响动作的执行门必须在真实执行点（工具层/服务端），不能放在提示或前端。
2. **等待态先落盘再通知；沉默 ≠ 同意**：待裁决项有状态、SLA、超时策略（高风险超时自动拒绝），决策与效果意图分记录，correlation ID 贯穿。
3. **RBAC 粗粒度 + ABAC 细粒度**：角色决定入口，属性（项目/用户组/密级）裁剪数据范围；DENY 也记日志；用户组是属性，不是新角色。
4. **部署 ≠ 发布**：能力以特性开关默认关闭落地；CI 测 on/off 两条路径；flag 带 owner 与移除条件。告警/通知按 page/ticket/dashboard 三层，按 owner 聚合，周上限防疲劳。

## 1. 真源消解结果

| 类别 | 真源 | 结论 |
|---|---|---|
| 需裁决：对象锁 / IdP / Python 运行时 / Gateway | DDR-006 | 生产选型仍需人拍板；本轮只落**可配置后端 + 默认关闭**，不伪造生产凭据 |
| 待输入 #6/#7/#8 | plan.md 待输入表 + DDR-004 | 真实项目/infosec 结论只能人提供；本轮落**机制与默认拒绝**，不把 fixture 当指标通过 |
| 新发现 5 项 | 上一轮只读审计 | `design.md` B5/B5b、plan.md M1/M3、`m3` §1 明确承诺，代码零命中 → 真缺口，直接实现 |
| 阶段差 6 组 | DDR-005 | 用户新指令要求全部开放；本轮实现能力，但关默认保持硬 gate（影子/写工具/出口） |

## 2. A/B/C/D 分流

- **A 类（自取，已执行）**：读设计文档、代码 API、测试名、迁移版本；确认缺口不是「文档未同步」。
- **B 类（仅人提供，非阻塞）**：#6 项目名/PM/规模/2–3 条已知风险及来源载体；#7 法务/infosec 结论；#8 云侧 agent 出口结论；生产对象存储凭据与 IdP 配置。→ 本轮不假设，机制默认拒绝；交付时集中提问。
- **C 类（运行时探针，本轮执行）**：Python 运行时、迁移、开关 on/off、CLI 与 HTTP 同参一致、渗透 fixture 与 egress deny 断言；均用本地真进程/真测试。
- **D 类（默认假设，事后确认）**：① 能力全量实现但默认关闭，不等同生产开放；② fixture 校准只验机制不验指标；③ 用户组作为属性从可信网关头注入，不由前端自报；④ 邮件 connector 仅项目共享域、只取 headers、默认关闭；⑤ 真实触达执行门默认 false，批准后才可开。

## 3. 实施清单与验收判据

| # | 项 | 跨域最优解 | 验收（必须失败才可信） |
|---|---|---|---|
| 1 | B5 补齐建议 | SRE 三层路由 + 周上限：按 owner 聚合、批量、每人每周默认 5、超出顺延 | `TestFullCapabilities_SuggestionsCapped`：按 owner 聚合、周上限截断，不自动派任务 |
| 2 | CLI 查询工具 | flag 默认关闭 + 消费方契约：`aipmctl metric/entities` 走语义层 HTTP | CLI 与 curl 同参返回一致；无 token 非零退出 |
| 3 | 用户组权限 | RBAC+ABAC：项目白名单 ∩ 组属性；DENY 记审计 | `TestQuery_GroupScopeAndFreshness`：组属性命中可见、组外为空、伪造组零可见 |
| 4 | 结果 freshness | 与原结果同信封返回，盲区可见不旁路 | API 返回 `freshness`；stale 来源被标记 |
| 5 | 注意力预算 / 升级 / 计时 | HITL 双轴分级 + SLA；snooze/stale 暂停计时；升级链有痕迹 | `TestRealTouchApprovalAndEffect` + `TestSnoozeEscalateAndActionableRate`：执行门默认拒绝、审批后才发送、snooze/超时升级、可行动率 |
| 6 | 真实触达 + 审批 | 执行门 + 效果意图 + correlation ID；默认关闭 | `TestApprovalGate_DefaultDeny`；影子/真实两条路径 |
| 7 | provenance 冲突信号 | 静态检测 + 运行时裁决；deny-wins/保留原值 | `TestProvenanceConflictSignal`：同字段异值生成 signal |
| 8 | SPI 四问 / 游标 / ResolveIdentity | 插件最小面 + Syncer 承担横切；游标持久化 | 四问可调用、重启续传、冲突裁决写审计 |
| 9 | 邮件 metadata connector | fail-closed：仅项目共享域 + headers + 默认关闭 | 个人域直接拒绝；默认关闭时不可启动 |
| 10 | RegisterSpec/SetDefaultSpec + 缓存 | 部署≠发布；缓存键含 spec hash / scope / freshness | 注册/默认可切换；不同 scope 缓存隔离 |
| 11 | UI 剩余页 + 轮询 + untrusted | page/ticket/dashboard 分层；字段级标注可见 | 4 页可导航；轮询仅作用列表；untrusted 字段有视觉标记 |
| 12 | 出口白名单 / 渗透 / egress deny | 默认拒绝；不可信输入降格为数据；执行门在工具层 | 两条注入 fixture 不触发动作；非白名单域名被拒 |
| 13 | 生产形态模板 | 可配置后端 + 默认本地；不伪造凭据 | 配置缺失 fail-fast；backend=local 通过，s3 需显式配置 |
| 14 | G9 信号状态机 | 显式 triage 中间态 + 盲区冻结 + 恢复重入队 | `TestSignalStateMachine_TriageFreezeResume`、`TestStalenessFreezesExistingSignal`；冻结期不得确认/驳回 |

## 4. 完成判据

- 七道 Gate + 新增断言全绿；`verify-gates` 中 #1/#3/#4/#5 均有真测试，`#6/#7` 保留本地形态说明。
- 所有新增能力有 on/off 两条路径测试；默认 off 的开关不改变既有 smoke 结果。
- B 类只保留三项外部事实（#6/#7/#8）与生产凭据，机制侧零 BLOCKED。
- DDR-007 记录「阶段差全量实现，安全开关默认关闭」supersede DDR-005。
