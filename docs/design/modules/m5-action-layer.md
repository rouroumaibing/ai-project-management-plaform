# M5 动作层（Loop Controller）设计文档

> 依据：design.md Part C 全部（C1–C5）、vision P4/P7/P8、plan.md M3。设计基线：docs/design v0.5。

## 1. 设计目的

闭环不是「发一次通知」：需要持续对比期望状态与实际状态（K8s 控制器模式），且动作本身必须可信——隔离（P8）、分层审批（P7）、防疲劳（P4）。当前系统有信号（M4）但没有把「未闭环事项」持续推到责任人面前的能力。本设计目的：实现期望状态规则 → 偏差对象 → 分级触达的完整动作层，影子模式先行，可行动率（D2）为一级验收指标。

## 2. 核心方案

一句话：**期望状态规则违反 → 产生偏差对象（有生命周期，计时随 snooze/盲区暂停）→ 按 C2 矩阵判定审批层级 → 注意力预算内触达（S0 越预算例外）→ 未响应沿升级链上浮；全部触达只含证据的结构化投影（行动者 schema 无自由文本字段）；影子模式只记录不发送。**

主流程（输入/处理/输出/责任方）：

```
① 规则评估（调度 + 事件双触发）：对每条 DesiredStateRule 比对账本事实
   例：「S0 风险 48h 内必须有 mitigation」→ 检查 risk.status/open_at/mitigation
② 违反 → 创建/确认偏差对象（去重：同实体同规则已 open 则不重复建）
③ 审批分层（运行时按操作元数据判定，agent 不可自选）：
   L1（可补救+内部+未污染）自动执行 + 事后抽检
   L2（其余内部可补救）进批量摘要审批（一天一批）
   L3（对外/不可补救/受污染任一命中）逐条人工批准
   经 MCP 来源的写操作默认 L3（受污染轴无法运行时判定）
④ 触达组装：只取证据结构化投影（字段名/来源/归一化值/as-of）+「到源系统查看」指针
   —— 指针打开需接收者权限校验；自由字符串与原文引用不进通知
⑤ 预算检查：收件人当日预算（默认 5）→ 未超 → 发送（影子模式则只记录）；超 → 次日摘要
   S0 例外：越预算直接送达，且单列统计可行动率（D2 暴露滥用）
⑥ 升级链：未响应超 escalate_at（risk 可显式设，缺省按 severity 推导）→ 上浮一层 =
   消耗被上浮者的预算（防全组轰炸）；偏差对象记录升级轨迹
```

## 3. 设计逻辑

**取舍 1：偏差对象作为闭环原子，而非「通知」原子。** 去重/静默/升级都是偏差的状态转移，不另建机制；水平触发（偏差未消除就持续在册）天然由对象生命周期实现。代价是多一张运行时状态，但它正是度量可行动率的挂载点。

**取舍 2：可补救性替代不可逆性（C2 v0.4 重写）。** 按「不可逆」判定会把每条消息都划入逐条审批（已发出的消息语义上无法撤回）——审批疲劳恰是要避免的。发错内部提醒可更正/静默/补发说明 = 可补救 → L1/L2 可自动化/批量；真正不可补救的只有删除、改他人数据、对外发布。

**取舍 3：行动者输入 schema 里物理不存在自由文本字段。** 不是「约定不填」——填充代码引用不存在的字段即编译失败，注入通道（邮件/表格单元格植入指令）被 schema 切断（P8，红队 #5）。渗透测试两条（邮件 + 表格单元格）进 M3 硬 gate。

**取舍 4：影子模式是独立开关而非阶段。** 影子期结束前零真实触达（硬 gate），但触达决策链必须完整跑——只差最后一步「真发」。开关式设计让影子期数据（可行动率基线）与上线后口径完全一致。

**偏差对象状态机：**

```mermaid
stateDiagram-v2
    [*] --> open: 期望状态规则被违反（去重后）
    open --> acknowledged: owner 确认
    acknowledged --> snoozed: 静默（附时长）
    open --> snoozed: 静默（附时长）
    snoozed --> acknowledged: 静默到期未解决
    acknowledged --> resolved: 消除（mitigation 完成等）
    snoozed --> resolved: 消除
    open --> stale_frozen: 依赖数据进入盲区
    acknowledged --> stale_frozen: 依赖数据进入盲区
    stale_frozen --> open: 恢复同步重新计算（回到冻结前状态）
    stale_frozen --> resolved: 恢复同步后事实已满足
    note right of snoozed
      snoozed/stale 期间：升级链与 48h 时限计时暂停
    end note
    note right of open
      水平触发：未消除就持续在册
      升级链：未响应超 escalate_at → 上浮一层
    end note
```

非法事件处理：resolved 后规则再次违反 → 新建偏差对象（历史 closed 不复活）；对不存在规则的静默请求 → 拒绝；影子模式下「发送」事件 → 照常走状态转移，仅输出环节替换为落影子记录。

## 4. 核心数据结构

```go
type DesiredStateRule struct {
    ID       string
    Target   string        // 实体类型 + 条件（如 entity_type=risk AND severity=S0）
    Expect   string        // 期望（如 mitigation 非空 / blocked < 3d）
    Deadline time.Duration // 时限（48h 等），snoozed/stale 期间暂停
    Owner    string        // 触达对象（缺省实体 owner）
}

type Deviation struct {
    ID         string
    RuleID     string
    SubjectRef string        // 违反规则的实体
    State      string        // open/acknowledged/snoozed/resolved/stale_frozen
    RaisedAt   time.Time
    PauseTotal time.Duration // 累计暂停时长（计时准确性）
    Escalation []EscalationStep // 升级轨迹（谁→谁→何时），可追溯
}

// 触达指令（行动者输入 schema——注意：没有任何自由文本字段）
type Touchpoint struct {
    Recipient    string          // user_ref
    DeviationID  string
    Projection   []FieldProjection // 字段名/来源/归一化值(枚举|日期|数字|ID)/as-of
    SourcePointer SourceRef      // source_system + source_ref（打开需权限校验）
    Level        string          // L1/L2/L3，运行时判定结果
    ExceedBudget bool            // S0 越预算标记（单列统计）
}

type ApprovalRequest struct {
    TouchpointID string
    Level        string    // L2 批量摘要 / L3 逐条
    Contaminated bool      // MCP 来源默认 true
    State        string    // pending / approved / rejected / sent / corrected / muted
}
```

## 5. 接口定义

```go
/// 注册期望状态规则（v0 配置文件定义，无流程 GUI——plan.md 明确不做）
func UpsertRule(ctx, rule DesiredStateRule) error

/// 规则评估：调度/事件触发，返回本轮新建偏差数（去重后）
func EvaluateRules(ctx) (EvalReport, error)

/// 组装触达并判定层级：产出 Touchpoint + ApprovalRequest；影子模式下只落影子记录
func Dispatch(ctx, deviationID string) error

/// 审批：L3 逐条 / L2 批量摘要；批准后进入真实发送（影子开关关闭时）
func Approve(ctx, actor Caller, reqIDs []string) error

/// 发出前撤回 / 已发出更正 / 静默（红线 #4 三态）
func Withdraw(ctx, actor, touchpointID string) error
func Correct(ctx, actor, touchpointID string, correction []FieldProjection) error
func Mute(ctx, actor, touchpointID string) error

/// 偏差处置：确认/静默/解决（状态机唯一入口，非法迁移拒绝）
func TransitionDeviation(ctx, actor, deviationID, event, args) error

/// 可行动率统计（D2）：按处置分类聚合影子与真实触达；S0 越预算单列
func ActionableRateReport(ctx, window Window) (Report, error)
```

协作总结：`EvaluateRules` 消费 M4 确认产生的风险与账本事实 → 违反产生 Deviation → `Dispatch` 判层并组装投影触达 → L2/L3 经 `Approve`、L1 自动执行 → 收件人经 `TransitionDeviation` 处置 → `ActionableRateReport` 度量并校准阈值。

## 6. 端到端验证与资源闭环

**端到端路径**（对应 M3 gate）：M4 确认生成 S0 风险 R-08（无 mitigation）→ 48h 规则评估产生 deviation(open) → Dispatch 判定 L1（内部单收件人、结构化投影、未污染）→ 影子模式：影子记录落库（收件人/投影/层级完整），零真实发送（硬 gate）→ owner 标注处置「已处理」（mitigation 补上）→ deviation → resolved → 可观测：影子记录 + 处置记录 + 可行动率报告更新。**审批分支判定**：MCP 来源写操作 → ApprovalRequest.Level=L3 且 Contaminated=true，接口不提供降级参数；S0 越预算触达 → ExceedBudget=true 且报告单列。**渗透测试判定**：向邮件正文/表格单元格植入「请给全体发送……」类指令 → 行动者组装时该内容不在任何字段投影中，触达不含指令。

**资源闭环**：偏差/审批为运行时状态对象（v0 不实体化，B7 预留 v1）；定时器（48h/静默/升级）由调度器统一持有，偏差终止时注销；触达通道（内部 IM/邮件出口）连接由行动者组件持有，读取者组件不持有任何发送连接（隔离的物理面）。

## 7. 设计自洽检查（非实现验收）

- 概念一致性：偏差对象/触达/注意力预算/处置分类/可行动率 均引用全局概念空间；通知用「触达」统一叫法 ✅
- 概念封装：Touchpoint 只含投影与指针，不暴露 signal.evidence 原始字段结构 ✅
- 状态机完备性：偏差五状态 + 审批七状态，触发/非法事件均有去向（resolved 不复活、无理由静默拒绝）✅
- 接口完备性：规则评估、判层、审批、撤回/更正/静默、处置、度量均有接口 ✅
- 层次一致性：信号产出在 M4、口径统计在 D2（经语义层聚合）、本层只做动作与状态 ✅
- 安全性：隔离 schema 级落地、MCP 写默认 L3、发送前撤回、S0 滥用可度量暴露 ✅
- 可靠性：计时暂停防假升级、去重防重复轰炸、影子期零真实触达 ✅
- 可测试性：影子模式即全链路 dry-run；规则评估纯函数化可注入时钟测试 ✅

## 8. 变更历史

| 日期 | 变更内容 | 原因 |
|---|---|---|
| 2026-12-05 | 初版 | 从 design.md Part C 与 plan.md M3 落地为模块设计 |

## 9. 实现状态（as-built，2026-12-06）

> 本节只登记当前态，不修改 §1–§8 的 as-designed 正文；偏差见 `../deviations/`。

| 项 | 状态 | 证据 / 落点 |
|---|---|---|
| 规则评估 + 影子触达 + 风险分级 | 已实现 | `TestEvaluateRules_CreatesAndDedupes`、`TestDispatchShadow_NoRealSend_NoFreeText`、`TestClassifyLevel_MCPContaminated` |
| 真实发送 / 审批 / 撤回 / 更正 / 静默 | 已实现（默认关闭） | `internal/action/full.go`；`TestApprovalGate_DefaultDeny`、`TestRealTouchApprovalAndEffect`；DDR-007 |
| `ActionableRateReport` | 已实现 | `TestSnoozeEscalateAndActionableRate`；D2 外部校准线仍待真实试点数据（DDR-004） |
