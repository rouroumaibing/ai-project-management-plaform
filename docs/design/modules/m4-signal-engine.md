# M4 信号引擎（signal engine）设计文档

> 依据：vision §四.5 / P9、design.md B3.6 / D1、plan.md M2。设计基线：docs/design v0.5。

## 1. 设计目的

人自述状态天然偏乐观（Snow 2007：60% 报告有偏差），只靠人登记的风险簿不可靠（P9：矛盾即信号）。当前系统只有账本（M1）与来源（M2），缺一个**从数据事实中自动发现风险候选**的模块。本设计目的：用确定性规则（v0 零 LLM，DEC-6）持续检出跨源矛盾、数据陈旧、过程异常三类信号，并按药物警戒纪律管理信号验证生命周期（确认/驳回附理由）。

## 2. 核心方案

一句话：**三类规则信号 = 对账本事实的确定性比对（无 LLM）；检出的观察事实直接落 signal 实体（trust=confirmed——观察本身是事实，风险判断待 triage）；triage 由人完成，确认后生成 risk/issue（confirmed_as 挂链），驳回必附理由。**

规则清单（每条：输入 → 比对逻辑 → 输出）：

| kind | 输入 | 比对逻辑 | 输出 signal |
|---|---|---|---|
| **contradiction** | M1 field_provenance 中同实体同字段的多来源原值 | 归一化后值不等（日期/枚举/数值/ID 按字段声明的类型归一）→ 且两值 as-of 均新鲜（非陈旧来源） | evidence[] = {source_a, value_a, as_of_a, source_b, value_b, as_of_b}，subject_refs[0] = 该实体 |
| **staleness** | M2 盲区记录 | 盲区**本身**即信号化呈现（看板可见），但不进入触达（C4：盲区不产生风险） | kind=staleness，随盲区消除自动关闭 |
| **process_fact** | M1 entity_transition 历史 | ① 同实体 target_date/due_date 被修改 ≥2 次；② 临期（距 due < 20% 迭代时长）无任务进展；③ 迭代 burn-down 持续偏离 | 事实型证据链（transition 序列），对「全体一致乐观」兜底（红队 #10） |

triage 流程：信号进入 owner 的未处置列表（owner = subject_refs[0] 实体的 owner，信封规则）→ 认可 → 生成 risk/issue（`confirmed_as` 指向之）→ 驳回 → 必附理由（D1 词表映射 `dismiss_reason`）。

## 3. 设计逻辑

**取舍 1：规则信号 trust=confirmed 而非 suggested。** suggested 记录会被聚合视图过滤（design.md B2），而矛盾信号恰恰是 M0 页面要展示的核心——观察是事实，应直接可见；「建议态」只留给 v1 的 LLM 抽取信号（extracted）。

**取舍 2：信号与风险分离，而不是检出即建风险。** 矛盾 ≠ 风险（可能是录入笔误）；药物警戒的教训是「信号 → 验证 → 确认」三段纪律，跳段会把误报直接变成风险噪音，摧毁信任（红队 #2 alert fatigue 的上游防线）。分离的代价是引入 triage 人力——用「驳回附理由 + 可行动率度量（D2）」控制其质量而非取消该步骤。

**取舍 3：v0 不做 extracted（LLM 抽取）。** 「邮件正文 vs 需求平台」的比对需要先抽取结构化值，依赖 LLM，DEC-6 已定平台零内嵌 LLM。S-1/M0 检查点对漏项标注「规则可自动化？」——规则可解的进本引擎 backlog，需 LLM 的留档作 DEC-6 复评输入。

**信号生命周期状态机：**

```mermaid
stateDiagram-v2
    [*] --> new: 规则检出（trust=confirmed）
    new --> triaged: owner 打开/认领（subject_refs 路由）
    triaged --> confirmed: 认可 → 生成 risk/issue，confirmed_as 挂链
    triaged --> dismissed: 驳回 → dismiss_reason 必填（duplicate/known/stale/not_a_risk/other+文本）
    confirmed --> [*]
    dismissed --> [*]
    new --> stale_frozen: 证据来源进入盲区（C4 计时冻结）
    stale_frozen --> new: 恢复同步重新计算
    note right of dismissed
      other 必附自由文本理由（存审计）；
      驳回记录进可行动率分母统计（D1/D2）
    end note
    note right of stale_frozen
      数据断档期间不产生假确认/假驳回
    end note
```

非法事件处理：未 triage 直接「生成风险」无此入口（接口层不提供）；重复确认同一信号 → 幂等返回已生成的 risk；dismissed 无理由 → 服务层拒绝（与 M1 状态机校验同层）。

## 4. 核心数据结构

signal 作为 M1 实体表中的一类（entity_type='signal'），特有字段：

```go
type Signal struct {
    Envelope                     // 信封：owner 默认 = subject_refs[0] 实体的 owner；trust=confirmed（规则信号）
    Kind         string   // contradiction / staleness / process_fact / extracted(v1)
    SubjectRefs  []string // ≥1：信号关于哪些实体（triage 路由依据）
    Evidence     []EvidenceItem // 每项 {source_a, value_a, as_of_a, source_b, value_b, as_of_b}
                             // 值可能是自由字符串——进通知的只有结构化投影（M5 C1 职责）
    DetectedAt   time.Time
    ConfirmedAs  string   // 条件：status=confirmed 时指向生成的 risk/issue
    DismissReason string  // 条件：status=dismissed 时必填（D1 词表映射）
}

type Rule struct {
    Kind      string
    Compile   func(ctx, ledger LedgerView) ([]SignalDraft, error) // 纯函数：账本事实 → 信号草稿
    cadence   time.Duration  // 扫描周期（contradiction 随写入事件触发；process_fact 每日）
}
```

规则是**纯函数**：输入账本只读视图、输出信号草稿，无副作用——可离线用合成矛盾 fixture 回放测试（M0b 校准）。

## 5. 接口定义

```go
/// 注册规则（插件式：新规则 = 新 Rule 注册，不改引擎）
func RegisterRule(r Rule) error

/// 触发一轮扫描（contradiction 由账本写入事件自动触发；process_fact 由调度触发）
/// 返回本轮新检出的信号数；检出即落账本（M1 AppendEntity）
func Scan(ctx, source string) (ScanReport, error)

/// triage：认可。生成 risk/issue 实体（走 M1 状态机校验），双向挂链
/// 幂等：重复确认返回既有 risk
func ConfirmSignal(ctx, actor Caller, signalID string, asEntity EntityDraft) (*Envelope, error)

/// triage：驳回。reason 必须 ∈ D1 词表；other 必须附文本，否则拒绝
func DismissSignal(ctx, actor Caller, signalID, reason, note string) error

/// 未处置信号查询（供语义层/看板：按 owner、severity、kind 过滤）
func ListOpenSignals(ctx, caller Caller, filter SignalFilter) ([]Signal, error)
```

协作总结：M1 写入事件触发 `Scan`（contradiction）→ 检出落 `signal` 实体 → 语义层按 owner 路由呈现 → 人经 `ConfirmSignal/DismissSignal` triage → 确认产物走 M1 状态机成为风险 → M5 的期望状态规则接管闭环。驳回理由喂 D1/D2 度量。

## 6. 端到端验证与资源闭环

**端到端路径**（对应 M2 gate「信号带 evidence + 驳回附理由」）：表格来源把 R-01 的 target_date 改为 12-27（需求平台仍是 12-20）→ 写入事件触发 Scan → contradiction 信号落账本（evidence 含两来源值 + 各自 as-of）→ owner（张三）在未处置列表看到 → 点认可 → 生成 risk R-08（S0 默认，status=open）→ 语义层三方查询该风险可见 → 可观测：signal 行（status=confirmed, confirmed_as=R-08）+ risk 行 + 审计行。**驳回分支判定**：不带理由驳回 → 接口拒绝；带「数据陈旧」驳回 → 信号关闭且进 D2 分母统计。**陈旧分支判定**：表格来源进入盲区 → 该信号转 stale_frozen，恢复后重新计算，期间无假确认。

**资源闭环**：规则扫描无长驻资源（contradiction 随写事件、process_fact 用调度器槽位）；信号草稿内存对象即用即弃；fixture 回放测试无外部资源。

## 7. 设计自洽检查（非实现验收）

- 概念一致性：信号/盲区/处置分类/可行动率/原值 全部引用全局概念空间 ✅
- 概念封装：对外接口用 Signal/Rule 概念命名，不暴露账本内部表结构 ✅
- 状态机完备性：new/triaged/confirmed/dismissed/stale_frozen 每状态的触发事件、非法事件（无理由驳回、重复确认）均有确定去向 ✅
- 接口完备性：三类规则检出（Scan/写入事件触发）、triage 两路径、未处置查询均有接口 ✅
- 层次一致性：写账本走 M1、呈现走 M3、通知投影归 M5（本模块只产出事实）✅
- 安全性：无 LLM（DEC-6）；evidence 自由字符串不出本层（M5 结构化投影纪律）✅
- 可测试性：规则为纯函数 + 合成 fixture 离线回放；精度/召回可预校准 ✅
- 可调试性：每信号带 evidence 与检出规则版本，误报可归因到具体比对逻辑 ✅

## 8. 变更历史

| 日期 | 变更内容 | 原因 |
|---|---|---|
| 2026-12-05 | 初版 | 从 design.md B3.6/D1 与 plan.md M2 落地为模块设计 |

## 9. 实现状态（as-built，2026-12-06）

> 本节只登记当前态，不修改 §1–§8 的 as-designed 正文；偏差见 `../deviations/`。

| 项 | 状态 | 证据 / 落点 |
|---|---|---|
| 规则信号 contradiction / staleness / process_fact | 已实现 | `TestScan_DetectsContradiction`、`TestStalenessAndProcessFacts` |
| 确认/驳回与关联风险 | 已实现 | `TestConfirm_GeneratesLinkedRisk`、`TestDismiss_RequiresReason` |
| `new → triaged → confirmed/dismissed` 中间态 | 已实现 | `TriageSignal/ConfirmSignal/DismissSignal`；`TestSignalStateMachine_TriageFreezeResume`；DDR-007 |
| `ListOpenSignals` | 已实现（复用唯一出口） | `GET /api/signals` 经语义层裁剪；`stale_frozen` 冻结与恢复见 `TestStalenessFreezesExistingSignal`；DDR-007 |
