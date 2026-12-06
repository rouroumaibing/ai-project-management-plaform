# M1 账本与存储（ledger）设计文档

> 依据：design.md Part B / B6、plan.md DEC-4。设计基线：docs/design v0.5（2026-12-05，纯设计阶段项目，无代码基线）。

## 1. 设计目的

当前系统没有任何持久层。风险的证据链可追溯（P5：origin 指向证据）与审计可信（P7/WORM）要求账本**只追加、只存无法事后重建的内容**；DEC-4 已定 PostgreSQL 单库 + CQRS-lite。本设计目的：为账本给出可实现的存储模型、写入协议与审计纵深，使「任何上浮风险可回放到原始证据」成为存储层保证而非应用约定。

## 2. 核心方案

一句话：**信封字段做关系列、扩展与证据做 JSONB 的单库账本；追加写是唯一写路径；审计行哈希链 + 库外只追加锚定；聚合可重算内容一律不落账本（由 M3 语义层投影承担）。**

核心写入流程（每步的输入/处理/输出/责任方）：

```
① M2 connector / 人工入口 / M4 信号引擎 产生实体变更请求
   输入：信封完整字段 + 来源打点（source_system + source_ref）
② 服务层状态机校验（不依赖前端）：校验 status 迁移合法性、条件必填
   （如 task.status=blocked ⇒ blocked_reason 必填；risk.status≥mitigating ⇒ mitigation 必填）
   校验失败 → 整体拒绝并返回结构化错误，不产生部分写入
③ 账本写入（单事务）：实体行 upsert 按实体 id；原值与 as-of 追加进 field_provenance 快照行；
   audit log 追加一行（含前一行哈希）
④ 投影失效通知：向 M3 发出实体失效事件，聚合投影按需重算（不阻塞写路径）
```

关键分支：来源冲突（同字段不同值）**不裁决**——两值都追加进 field_provenance，由 M4 生成 contradiction 信号；账本层无冲突合并逻辑。

## 3. 设计逻辑

**取舍 1：为什么不是全套 Event Sourcing。** EventStoreDB/Kafka 的完整事件溯源审计天然完美，但查询需额外投影层、运维高一档，v0 团队规模撑不起。借其**模式**（追加写 + 当前状态是投影）不借其基础设施；`origin_ref` 的 `{type: entity|event, …}` 结构已为 v1 事件实体化预留（design.md B7）。

**取舍 2：为什么 WORM 必须纵深而非触发器。** PG 超级用户/表属主可禁用触发器、改权限——「触发器强制」单靠数据库机制不成立。四层纵深：

```
① 应用角色不持有 DDL 与超级权限（权限面收窄）
② 审计行哈希链：每行含 prev_hash，改任一行即断链
③ 哈希锚定：定期把链尾哈希同步到库外只追加存储（对象存储保留锁）
④ 篡改测试：高权限账号改/删审计行，哈希链校验必须发现（plan.md M0a 硬 gate）
```

**实体状态机（服务层校验，非法迁移一律拒绝并返回错误，不静默纠正）：**

```mermaid
stateDiagram-v2
    direction LR
    state requirement {
        [*] --> draft
        draft --> clarifying
        clarifying --> reviewing
        reviewing --> confirmed
        confirmed --> in_progress
        in_progress --> delivered
        delivered --> closed
    }
    state task {
        [*] --> todo
        todo --> doing
        doing --> blocked
        doing --> done
        blocked --> doing
    }
    state risk {
        [*] --> open
        open --> mitigating
        mitigating --> monitoring
        monitoring --> closed
    }
    state issue {
        [*] --> issue_open: open
        issue_open --> in_progress
        in_progress --> resolved
        resolved --> verified
    }
    state initiative {
        [*] --> planning
        planning --> active
        active --> closed
    }
```

signal 的生命周期状态机在 M4 定义（其 `status` 与信封 `trust` 正交：trust 表建议/确认态，status 表生命周期）。

## 4. 核心数据结构

```sql
-- 实体表：信封字段为关系列（约束+索引），扩展与证据为 JSONB + GIN
CREATE TABLE entity (
  id            TEXT PRIMARY KEY,          -- ULID
  entity_type   TEXT NOT NULL CHECK (entity_type IN
                 ('requirement','task','risk','issue','initiative','signal')),
  title         TEXT NOT NULL,
  status        TEXT NOT NULL,             -- 各实体状态机，服务层校验
  trust         TEXT NOT NULL DEFAULT 'confirmed' CHECK (trust IN ('confirmed','suggested')),
  owner         TEXT NOT NULL,             -- user_ref，唯一必填责任人
  roles         JSONB DEFAULT '[]',
  scope_project TEXT NOT NULL,             -- ACL 映射，无法映射的记录不产生（M2 责任）
  scope_groups  JSONB DEFAULT '[]',
  source_system TEXT NOT NULL,
  source_ref    TEXT NOT NULL,
  origin        JSONB NOT NULL,            -- origin_ref[]（v0 冻结结构）
  field_provenance JSONB,                  -- [{field, source_system, source_ref, value, as_of}]
  ext           JSONB,                     -- [{name, value, schema_ref, version}]，注册制
  created_at    TIMESTAMPTZ DEFAULT now(),
  updated_at    TIMESTAMPTZ DEFAULT now()
);
CREATE INDEX idx_entity_scope ON entity (scope_project, entity_type, status);
CREATE INDEX idx_entity_prov ON entity USING GIN (field_provenance);
CREATE INDEX idx_entity_origin ON entity USING GIN (origin);

-- 实体状态迁移历史（追加）：as-of 查询与回放的事实来源
CREATE TABLE entity_transition (
  seq         BIGSERIAL PRIMARY KEY,
  entity_id   TEXT NOT NULL REFERENCES entity(id),
  field       TEXT NOT NULL,               -- 迁移的字段（status 等）
  old_value   TEXT, new_value TEXT NOT NULL,
  actor       TEXT NOT NULL,               -- user_ref / connector:<id> / system
  at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 审计表（追加写，WORM 四层纵深）
CREATE TABLE audit_log (
  seq        BIGSERIAL PRIMARY KEY,
  actor      TEXT NOT NULL,
  action     TEXT NOT NULL,                -- write / query_deny / triage / approve ...
  object_ref TEXT NOT NULL,
  detail     JSONB,
  prev_hash  TEXT NOT NULL,                -- 前一行哈希，改任一行即断链
  row_hash   TEXT NOT NULL                 -- sha256(prev_hash || payload)
);
```

关系模型：initiative 1..n requirement 1..n task；risk/issue 经 `linked_entities` 双向挂靠任意实体；signal 经 `subject_refs[]` 指向任意实体（结构在 entity 行内，关系图见 design.md B4）。

## 5. 接口定义

```go
/// 追加或更新实体：唯一写入口。先过服务层状态机校验，失败整体拒绝
/// 返回 (entity, nil)；状态迁移非法返回 ErrIllegalTransition（含合法迁移集）
func AppendEntity(ctx, e *Envelope) (*Envelope, error)

/// 追加字段级 provenance（原值 + as-of），不改展示值；同字段多值并存即为冲突事实
func AppendProvenance(ctx, entityID string, p Provenance) error

/// 追加审计行：账本内部唯一调用点，应用侧不可绕过；返回行哈希用于库外锚定
func AuditAppend(actor, action, objectRef string, detail []byte) (rowHash string, err error)

/// as-of 时点查询：取 entity_transition + field_provenance 快照重建历史状态（Git「检出」直觉）
func EntityAt(ctx, entityID string, at time.Time) (*Envelope, error)

/// 审计链校验：从锚点回放全链验证哈希连续性；篡改测试即调用此接口断言发现断链
func VerifyAuditChain(ctx, fromSeq uint64) (chainOK bool, brokenAt uint64, err error)

/// 库外锚定：把链尾哈希写入只追加对象存储（保留锁），定期执行
func AnchorChain(ctx) error
```

协作总结：M2/M4/M5 通过 `AppendEntity/AppendProvenance` 写入（唯一写路径）→ 每次写入内部触发 `AuditAppend` → 定时任务 `AnchorChain` 锚定 → 争议时 `EntityAt` 回放 + `VerifyAuditChain` 证明审计未被篡改。

## 6. 端到端验证与资源闭环

**端到端路径**：connector 拉到一条需求（来源 A，target_date=12-20）→ `AppendEntity` 落库（可观测：entity 行 + transition 行 + audit 行各 1，行哈希链连续）→ 表格来源 B 给出 target_date=12-27 → `AppendProvenance` 追加原值（field_provenance 出现两条同字段记录）→ M4 据此生成 contradiction 信号 → 语义层查询该实体返回展示值 12-20（来源优先级）→ 判定标准：`EntityAt(昨天)` 能重建 12-20 写入前的状态；`VerifyAuditChain` 全绿；手工改一行审计后 `VerifyAuditChain` 返回 brokenAt=该行。

**资源闭环**：DB 连接池由服务层统一持有并随进程释放；快照/审计行永不删除（无释放点，即其生命周期 = 账本生命周期，显式声明）；库外锚定对象使用对象存储**保留锁（WORM 策略）**，写入后任何角色不可删——锚定失败的补偿：重试直至成功，锚定间隙的链仍在库内哈希连续，不丢审计。

## 7. 设计自洽检查（非实现验收）

- 概念一致性：全文用「信封/原值/展示值/审计行/锚定」，无同义异名 ✅
- 状态机完备性：六实体状态机每状态合法迁移已列；非法迁移统一「拒绝+错误」，无空洞 ✅（signal 生命周期归 M4，不在此重复定义）
- 接口完备性：设计逻辑提到的迁移校验（AppendEntity 内部）、as-of（EntityAt）、篡改发现（VerifyAuditChain）均有对应接口 ✅
- 层次一致性：聚合/裁剪不在此层（归 M3）；冲突裁决不在此层（归 M4）✅
- 安全性：scope 列写入即 ACL 映射结果，读取裁剪归 M3；条件必填与状态机校验防脏写 ✅
- 可靠性：单事务写入防部分写；锚定失败可重试且不破坏链 ✅
- 可测试性/可调试性：VerifyAuditChain 即可观测入口；transition 表即回放日志 ✅

## 8. 变更历史

| 日期 | 变更内容 | 原因 |
|---|---|---|
| 2026-12-05 | 初版 | 从 design.md B/B6 与 DEC-4 落地为模块设计 |

## 9. 实现状态（as-built，2026-12-06）

> 本节只登记当前态，不修改 §1–§8 的 as-designed 正文；偏差见 `../deviations/`。

| 项 | 状态 | 证据 / 落点 |
|---|---|---|
| Schema 基础版 + 五实体/signal + 追加写账本 | 已实现 | `internal/ledger/migrate.go`、`001_ledger.sql`；`TestCreateEntity_AppendsAuditAndHistory` |
| 状态机写入口 `CreateEntity` + `UpdateEntityStatus` | 已实现 | `internal/ledger/ledger.go`（设计中的 `AppendEntity` 拆成两个入口） |
| `AppendAuditEvent` / `QueryAt` / `VerifyAuditChain()` | 已实现（签名差异） | `internal/ledger/ledger.go`；无 `fromSeq` 起点参数；`EntityAt` 信封未实现，返回 `map[string]string` |
| WORM 纵深（权限 + 哈希链 + 库外锚定） | 已实现（本地目录形态） | `internal/ledger/anchor.go`、`cmd/anchorctl`；DDR-001 / DDR-006 |
| `ext` schema 注册表、关系表 | 已实现 | `internal/ledger/full.go`、`005_full_capabilities.sql`；`TestFullCapabilities_ExtSchemaAndRelations`；DDR-007 |
