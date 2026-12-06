# M3 语义层（semantic layer）设计文档

> 依据：vision P3/P6、design.md B4/C6、plan.md M1 gate。设计基线：docs/design v0.5。

## 1. 设计目的

「AI / 看板 / CLI 消费同一口径，不允许绕过语义层直接查库」（P3）——语义层是**唯一数据出口**，也是权限三态（项目/用户/用户组）与层级可见性（C6 矩阵）的统一执行点。当前系统无出口层，若各消费方自建查询，口径漂移与越权将不可避免。本设计目的：提供带权限裁剪、口径一致、可被 CLI/MCP/看板三方共用的查询与聚合出口。

## 2. 核心方案

一句话：**查询与聚合全部收口到语义层 API；权限三态在查询编译期强制裁剪（deny-by-default）；聚合口径定义为版本化的指标注册表，用口径回归测试兜底上游规范变动（DEC-3 不锁版本）；越权与拒绝全部写审计。**

查询处理流程（输入/处理/输出/责任方）：

```
① 消费方（CLI/MCP/看板/页面）发起查询：QuerySpec{entity/metric, filter, dims, as_of?}
   附调用者身份（per-user，禁止共享凭据——C7 纪律 3）
② 身份 → 权限解析：用户 ∈ 哪些 scope（项目/用户/用户组三态）+ 角色层级（C6：公司/部门/PM）
③ 查询编译：把 QuerySpec 编译为对 M1 账本/投影的只读访问计划；
   裁剪条件作为不可绕过的过滤谓词注入（不是消费方自己传 scope 参数）
④ 执行：投影优先（聚合走物化视图，可从账本重算）；as_of 走 M1 EntityAt/快照
⑤ 返回：结果 + 每个字段的数据新鲜度标记（来自 M2 ListBlindSpots，让残缺事实可见）
⑥ 审计：记录 actor/query/结果规模；越权查询 → 空结果 + 审计（gate：plan.md M1）
```

## 3. 设计逻辑

**取舍 1：裁剪在编译期注入谓词，而非执行后过滤。** 后过滤 = 先把数据拉出来再删，越权数据曾经过网络与内存，且有「忘了过滤」的实现风险；编译期谓词让越权数据**根本不在结果集中**。代价是每个投影都要带 scope 列参与——M1 的实体表设计已支持。

**取舍 2：指标注册表 + 口径回归测试，而非锁规范版本。** DEC-3 已定不锁版本；兜底 = 开放规范的描述进注册表（名称/维度/计算式/引用的规范条目），每次升级跑回归测试对比历史口径，上游 0.x 变动若改变结果，测试红 → 显式修订并记录变更历史，禁止静默漂移。

**取舍 3：聚合用可重算投影而非实时全表算。** 账本是唯一事实，投影挂了重算即可；实时算在大聚合下延迟不可控。M1 写入时发失效事件，投影按需重建。

**C6 可见性矩阵的执行语义**（角色 × 粒度，编译期映射为谓词与字段遮蔽）：

| 角色 | 默认粒度 | 可下钻至 | 个人任务明细 |
|---|---|---|---|
| 公司级 | 组合/项目级 | 需求与风险层 | 不可见（回放为脱敏证据，C6 ④） |
| 部门级 | 项目级 | 迭代与风险层 | 不可见 |
| PM / 直属主管 | 需求级 | 个人任务层 | 可见；访问写日志且被访问人可查（C6 ⑤） |

越权/无数据返回语义统一为「空结果 + 审计」，不区分「无权限」与「无数据」，避免用空/非空差异探测权限边界。

## 4. 核心数据结构

```go
// QuerySpec：所有消费方的统一查询描述
type QuerySpec struct {
    Kind    string            // "entities" | "metric"
    Target  string            // 实体类型 或 指标名（注册表键）
    Filter  []FilterClause    // 字段条件（枚举/日期/数值/ID）
    Dims    []string          // 聚合维度：version / iteration / scope_project
    AsOf    *time.Time        // 时点查询，缺省 = now
}

// 指标注册表条目（口径的唯一定义处）
type MetricDef struct {
    Name       string   // 如 risks_open_s0s1 / signal_actionable_rate
    Expr       string   // 计算式（对投影字段）
    Dims       []string // 允许的聚合维度
    SourceSpec string   // 引用的开放规范条目（可空）
    Version    int      // 注册表内版本，变更走回归测试
}

// 查询结果：带新鲜度标记
type Result struct {
    Rows     []map[string]any
    Freshness []FreshMark   // 参与本次结果的来源与其新鲜度（盲区可见，C4）
}
```

## 5. 接口定义

```go
/// 实体查询：按 scope 强制裁剪后返回；as_of 支持时点回放
/// 无权限 → 空结果 + 审计（不报错，防权限探测）
func Query(ctx, caller Caller, spec QuerySpec) (Result, error)

/// 聚合指标：指标必须已注册；未注册指标返回明确错误（不允许 ad-hoc SQL 口径）
func Aggregate(ctx, caller Caller, spec QuerySpec) (Result, error)

/// 指标注册：新增/修订 MetricDef，触发口径回归测试全量执行，红则拒绝注册
func RegisterMetric(ctx, def MetricDef) error

/// 投影重建：收到 M1 失效事件后重算对应聚合（幂等，可并发）
func RebuildProjection(ctx, metric string) error

/// 个人层访问记录：PM/主管查看个人任务明细时落访问日志（被访问人可查，C6 ⑤）
/// 依赖 per-user 凭据（M6 C7 纪律 3）
func LogPersonalAccess(ctx, viewer, target string) error
```

协作总结：CLI/M7 看板/M6 MCP/前端页面全部经 `Query/Aggregate` 取数 → `RegisterMetric` 是口径唯一变更入口 → `RebuildProjection` 由 M1 失效事件驱动 → `LogPersonalAccess` 服务 C6 ⑤。**没有提供「绕过裁剪」的管理员查询接口——管理员审计走 M1 直查审计表（只读、写审计）。**

## 6. 端到端验证与资源闭环

**端到端路径**（对应 M1 gate「三方数字一致」）：M4 生成一条 S0 风险 → CLI `Aggregate(risks_open_s0s1, dims=[project])`、MCP 工具同参调用、看板 Spec 引用同指标——三方返回数字一致（gate）→ 可观测：三次查询各 1 条审计；换公司级账号执行同查询带个人明细维度 → 空结果 + 审计 + 个人明细字段遮蔽。**越权判定**：无 scope 用户查询 → 空 + 审计，且与「该项目确实无记录」的空结果不可区分（都为空集）。

**扩展性验收用例（PMBOK 8 财务域 EVM）**：挣值类**派生指标**（SPI = EV/PV、CPI = EV/AC）不得硬编码——用例要求 `RegisterMetric` 注册 SPI/CPI（Expr 引用已注册的 ev/pv/ac 基础指标）成功，M7 Spec 引用后看板数字与手工计算一致，且口径回归测试能拦截「计算式被改错」。v0 指标集不含 EVM（「明确不做」不变），此用例只验证注册表对派生指标的扩展能力——若必须硬编码才能实现，即注册表设计不合格。

**资源闭环**：投影物化视图的重算任务由失效事件队列驱动，队列消费完成即释放；查询连接复用 M1 池；as-of 快照读取为无状态操作。无本模块持有的长生命周期资源。

## 7. 设计自洽检查（非实现验收）

- 概念一致性：展示值/原值/scope/盲区/触达均引用全局概念空间 ✅
- 层次一致性：状态机校验在 M1、ACL 映射在 M2、信号在 M4——语义层只做出口与裁剪，不承担其他层职责 ✅
- 接口完备性：设计逻辑提到三方消费、口径变更、投影重建、个人访问日志均有接口 ✅
- 安全性：deny-by-default、越权空结果+审计、个人层访问日志、per-user 身份（与 M6 纪律呼应）✅
- 可靠性：投影可重算、失效事件幂等；账本不可用时查询显式失败而非返回陈旧投影冒充实时 ✅
- 可测试性：口径回归测试是内建机制；同一 QuerySpec 对三方出口的一致性可断言 ✅

## 8. 变更历史

| 日期 | 变更内容 | 原因 |
|---|---|---|
| 2026-12-05 | 初版 | 从 vision P3/P6 与 design.md C6 落地为模块设计 |
| 2026-12-05 | §6 新增 EVM 派生指标注册扩展性验收用例 | PMBOK 8 对标（pmbok8-alignment.md）：验证注册表扩展能力，不进 v0 指标集 |

## 9. 实现状态（as-built，2026-12-06）

> 本节只登记当前态，不修改 §1–§8 的 as-designed 正文；偏差见 `../deviations/`。

| 项 | 状态 | 证据 / 落点 |
|---|---|---|
| 唯一查询出口 + 项目白名单裁剪 + 越权空结果审计 | 已实现 | `internal/semantic/semantic.go`；`TestQuery_ScopeEnforcedWithAudit`、`TestQuery_PMWithoutProjectScopedToWhitelist` |
| 用户组属性（ABAC） | 已实现 | `X-Caller-Groups` 仅由网关注入；`TestQuery_GroupScopeAndFreshness`、`TestCallerFromRequest_QueryProjectOnlyOnRender`；DDR-007 |
| 聚合指标与口径回归 | 已实现 | `TestMetrics_GoldenRegression`、`TestRender_DataSurfaceForFrontend` |
| 盲区 / freshness | 已实现（同信封） | `EntityRow.Freshness` 随查询结果返回；`TestQuery_GroupScopeAndFreshness`；盲区横幅保留；DDR-007 |
| 个人层访问日志 + 被访问人可查 | 已实现 | `TestPersonalAccess_LoggedAndSubjectScoped`、`TestPersonalAccess_ExecDoesNotLog`；DDR-003 |
| EVM（SPI/CPI）派生指标 | 未实现（阶段差） | 无测试与数据；DDR-005 |
