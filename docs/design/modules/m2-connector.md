# M2 Connector 与身份映射（connector）设计文档

> 依据：design.md A2（Fivetran/MDM 映射行）、B1.7、C4、plan.md M0a/M0b。设计基线：docs/design v0.5。

## 1. 设计目的

风险散落在邮件、表格、第三方系统，跨系统适配是数据底座的入口。当前系统无任何来源接入能力。本设计目的：把 connector 做成**工业化产品**而非一次性脚本（A2 教训：这是最易被低估工作量的模块）——只读接入、健康监控、schema 漂移检测、ACL 权限随数据传播、身份别名归一，全部是 connector 框架的一级能力，各来源插件只实现差异部分。

## 2. 核心方案

一句话：**统一 Connector SPI（拉取/健康/漂移/ACL 四个必答问题）+ 框架层统一实现调度、监控、盲区生成与身份映射；来源插件只做协议适配。**

同步周期流程（输入/处理/输出/责任方）：

```
① 调度器按来源声明的频率触发 pull(source)（只读，带断点续传游标）
② 插件返回原始记录批次 + 源系统 ACL 信息
③ 框架层逐条：ACL 映射为 scope —— 映射成功 → 继续；映射失败 → 该记录默认拒绝并记审计（不静默丢弃也不放大可见性）
④ 身份归一：源别名 → identity_map 查 user_ref；命中 confirmed → 填 owner；
   未命中 → 建议态映射（pending）交人工；冲突 → identity_map.state=conflict 保留，不算法拍板
⑤ 字段比对：插件声明的字段映射表 → 值 + as-of 写入账本（AppendEntity / AppendProvenance）
⑥ 健康回写：同步成功时间戳、批次大小、错误计数 → 框架健康表
⑦ 新鲜度判定：now - last_sync > 阈值（来源声明，如 tracker 1h / mail 12h）→ 生成盲区记录（C4），
   不产生风险、不触发触达；恢复同步后盲区消除
```

异常路径：插件抛错 → 健康表记失败 + 退避重试（指数退避，上限 5 次）→ 连续失败达到失联阈值 → **5 分钟内报警**（红线 #3，框架责任）→ 失联期间数据过期走盲区，不产生假风险（红队 #9）。

## 3. 设计逻辑

**取舍 1：拉取（pull）而非推送（webhook）作为 v0 统一模式。** webhook 各来源实现不一、内网穿透配置复杂；pull + 断点游标可以统一调度与重试语义，且天然支持「失联检测」。代价是新鲜度受轮询间隔限制——用来源各自声明的阈值补偿。

**取舍 2：ACL 映射失败默认拒绝而非默认放行。** 服务账号拉到的数据 ≠ 所有人可读（A2 企业搜索教训）；放行会把私密项目放大给更大范围的人。拒绝的代价是漏数据（可观测：审计中有拒绝记录），放行的代价是泄露（不可逆），不对称风险决定默认值。

**取舍 3：身份冲突保留不裁决（MDM 纪律）。** 算法拍板「zhang.s = 张三」一旦错了，整个 owner 路由（触达/升级链）跟着错且无人知道。冲突进 `state=conflict` 由人工裁决，错只错一次且可见。

**connector 健康状态机（框架层维护）：**

```mermaid
stateDiagram-v2
    [*] --> normal: 首次同步成功
    normal --> stale: now-last_sync > 新鲜度阈值
    stale --> normal: 同步成功
    normal --> disconnected: 连续失败 ≥ 失联阈值
    stale --> disconnected: 连续失败 ≥ 失联阈值
    disconnected --> normal: 同步成功
    note right of disconnected
      进入即触发 5 分钟内报警（红线 #3）
      失联期间：只产生盲区，不产生风险
    end note
    note right of stale
      stale 期间既有偏差冻结（M5 的 stale 计时暂停）
    end note
```

非法事件处理：阈值内偶发失败 → 停留 normal，仅健康表记错误计数（不报警）；恢复后不补发「曾失联」通知（盲区横幅已覆盖）。

## 4. 核心数据结构

```go
// Connector SPI：来源插件实现的四个必答问题
type Connector interface {
    Pull(ctx, cursor Cursor) (Batch, Cursor, error)  // 增量拉取：原始记录 + 新游标（断点续传）
    Health(ctx) (HealthReport, error)                // 来源可达性/配额（框架聚合为状态机）
    Schema(ctx) (FieldMap, error)                    // 源字段 → 实体字段映射声明（漂移检测基准）
    ACL(ctx, record Ref) (ACLEnvelope, error)        // 该记录的源系统可见范围（scope 映射依据）
}

// 框架层状态（健康表）
type ConnectorState struct {
    Source       string    // 来源标识
    Phase        string    // normal / stale / disconnected
    LastSync     time.Time
    FailCount    int       // 连续失败计数
    FreshnessTTL time.Duration // 来源声明阈值
    Cursor       Cursor    // 断点续传游标（持久化，重启可续）
}

// 身份映射（基础设施表，非业务实体）
type IdentityMap struct {
    Alias           string // 来源系统中的账号/姓名/邮箱
    UserRef         string // 平台统一用户
    SourceSystem    string
    MatchConfidence string // exact / heuristic / manual
    State           string // confirmed / pending / conflict（冲突保留，人工裁决）
}
```

## 5. 接口定义

```go
/// 注册来源插件：声明拉取频率、新鲜度阈值、字段映射表；框架据此调度
func RegisterConnector(c Connector, cfg SourceConfig) error

/// 手动触发一次同步（调试/补数用）；返回同步摘要（条数、拒绝数、冲突数）
func SyncNow(ctx, source string) (SyncSummary, error)

/// 盲区查询：当前哪些来源处于 stale/disconnected、过期多久（M3/看板消费）
func ListBlindSpots(ctx) ([]BlindSpot, error)

/// 身份裁决：人工确认 alias→user 归属；conflict/pending → confirmed
func ResolveIdentity(ctx, alias, userRef string) error

/// 漂移检测：对 Source.Schema 与上次基线做 diff，字段删除/改名/类型变更 → 报警
/// （gate：人为改源 schema，下次同步必须命中，plan.md M0b）
func DetectSchemaDrift(ctx, source string) (drifts []Drift, err error)
```

协作总结：调度器按 `RegisterConnector` 配置周期调 `Pull` → 框架做 ACL 映射 + 身份归一 → 写 M1 账本 → `Health/Schema` 支撑状态机与漂移检测 → `ListBlindSpots` 供语义层/看板呈现盲区；`SyncNow`/`ResolveIdentity` 是人工运维入口。

## 6. 端到端验证与资源闭环

**端到端路径**（对应 M0a 硬 gate）：源系统改一条需求的 target_date → 下个周期 Pull 捕获 → ACL 映射为 scope → 身份归一填 owner → `AppendProvenance` 落原值 + as-of → 语义层查询可见（scope 内用户）→ 可观测产物：entity/transition/audit 各 1 行、健康表 last_sync 刷新。**异常分支判定**：删掉该记录的 ACL → 下次拉取映射失败 → 审计出现默认拒绝记录且该实体对无权用户不可见；停掉源系统 5 分钟 → 健康表 disconnected + 报警产生；人为改源 schema → `DetectSchemaDrift` 命中。

**资源闭环**：每个 connector 单独的 HTTP 连接与限速配额由插件持有、框架在 `RegisterConnector`/进程退出时统一回收；同步游标持久化于框架健康表（崩溃恢复后从断点续传，不重拉全量）；批量写入复用 M1 连接池，无独立连接。

## 7. 设计自洽检查（非实现验收）

- 概念一致性：盲区/来源/scope/身份冲突 全部沿用 README 概念空间，未造新词 ✅
- 状态机完备性：normal/stale/disconnected 三状态、成功/超时/连续失败事件均有去向；偶发失败不迁移 ✅
- 接口完备性：漂移检测、盲区查询、人工裁决、手动同步在设计逻辑中均有触发场景 ✅
- 层次一致性：scope 消费在 M3、冲突信号产生在 M4、新鲜度冻结对 M5 的影响在 M5 引用，本模块只负责产生事实 ✅
- 安全性：默认拒绝 + 拒绝审计；身份 pending 不赋权；只读 SPI 无任何写源能力（P8 读取者侧）✅
- 可靠性：断点续传 + 退避重试 + 失联报警 + 盲区兜底假警报 ✅
- 可测试性：`SyncNow` + 合成 fixture 即可隔离测试；健康状态机可注入时钟 ✅

## 8. 变更历史

| 日期 | 变更内容 | 原因 |
|---|---|---|
| 2026-12-05 | 初版 | 从 design.md A2/B1.7/C4 与 plan.md M0a/M0b 落地为模块设计 |

## 9. 实现状态（as-built，2026-12-06）

> 本节只登记当前态，不修改 §1–§8 的 as-designed 正文；偏差见 `../deviations/`。

| 项 | 状态 | 证据 / 落点 |
|---|---|---|
| `Source` 插件接口 | 已实现（四问） | `FullSource` 的 `FetchAll/Fields/Health/ACL`；`TestFullSourceAndCursor`；DDR-007 |
| 同步、ACL 映射、身份冲突落库 | 已实现 | `TestSync_ImportsAclIdentityIdempotent`、`TestIdentity_ResolveAndConflict`、`TestHealth_DisconnectAndRecover` |
| 漂移检测 | 已实现（私有） | `TestSchemaDrift_Detected`；`detectDrift` 未导出为设计签名 |
| 邮件 metadata connector | 已实现（默认关闭） | `MailSource` 共享域白名单 + headers-only；`TestMailMetadataFailClosed`；DDR-007 |
| `ResolveIdentity` 人工裁决入口、游标持久化 | 已实现 | `internal/connector/full.go`、`007_identity_resolution.sql`；`TestResolveIdentityConflict`、`TestFullSourceAndCursor`；DDR-007 |
