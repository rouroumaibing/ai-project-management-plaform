# Phase 1 探索记录 — 全模块开发（M2–M7 + 前端）

> 任务定档（B 类已答复）：范围=前后端均实现；深度=每模块首闭环；形态=每模块独立服务；完成判据=端到端数据流 + 各模块测试全绿。
> 本文件是后续所有步骤的唯一事实来源。

## 1. 探针与实测结果

| # | 探针 | 结果 | 证据 |
|---|---|---|---|
| P1 | MCP Go SDK 可用性 | ✅ `github.com/modelcontextprotocol/go-sdk v1.9.0` 拉取成功 | go.mod |
| P2 | MCP API 面签名（读 SDK 源码确认，非凭印象） | ✅ `AddTool[In,Out](server, *Tool, ToolHandlerFor[In,Out])`；handler 签名 `func(ctx, *CallToolRequest, In) (*CallToolResult, Out, error)`；`NewInMemoryTransports()` 供测试回环 | SDK source mcp/tool.go:58, transport.go:183 |
| P3 | MCP in-memory 回环 | ✅ server.Run(阻塞,须goroutine) + client.Connect + CallTool → `TEXT: {"reply":"echo:hello"}`（结构化输出自动序列化为 JSON 文本） | probes/mcp-probe/main.go 实跑 |
| P4 | Docker/PG 环境 | ✅ docker 29.6.2、PG accepting（compose ledger-db） | 环境探测 |
| P5 | 现有账本 schema 与模块契约差异 | ⚠️ 见 §2 差异表 | 迁移 001 vs m1-ledger.md §4 |

## 2. 与设计文档的差异表（探索发现）

| # | 设计契约（m1-ledger.md §4） | 现有实现（001_ledger.sql） | 影响 | 处置 |
|---|---|---|---|---|
| 1 | entity 表含 `origin/field_provenance/ext/roles/scope_groups` JSONB 列 | entities 表无这些列 | M4 矛盾检测、M6 untrusted 标注、M3 聚合维度均依赖 | **迁移 002 扩列**（追加，不破坏已有） |
| 2 | 同实体同字段多来源原值并存（AppendProvenance） | 只有 field_history（status 时点），无来源维度 | contradiction 信号的数据前提 | 002 新增 `entity_provenance` 表（entity_id/field/source_system/source_ref/value/as_of） |
| 3 | 审计表名 audit_log | audit_chain（字段语义等价：actor/action/entity_id/payload/prev_hash/row_hash） | 无功能差异 | 保留现名，文档差异记录于此（契约以实现为准的命名偏差，不改） |
| 4 | severity/due_date/mitigation 等风险字段 | 无列 | M3 过滤/M5 规则评估需要 | 放 `ext` JSONB（设计 B1：扩展字段吸收变更；GIN 索引可查） |
| 5 | signal 是 entity_type 之一，生命周期在 M4 | 信封校验 validTypes 未含 signal 特有字段 | signal 的 kind/subject_refs/evidence 等 | signal 特有字段放 ext；状态机校验在 M4 服务层（与契约一致） |

## 3. 前提清单（已确认）

1. Docker + compose PG 就绪（P4）；Go 1.27；pgx v5.13
2. MCP SDK v1.9.0 已进 go.mod（P1/P3）
3. 账本首闭环已交付（3e8190f + 94b120e）：Store/Migrate/CreateEntity/UpdateEntityStatus/QueryAt/VerifyAuditChain + 双层 WORM + 篡改检出
4. 前端参照 docs/design/ui/ai-pm-platform-UI-原型.html（M0a 只读：工作台 + 风险与信号）

## 4. 设计决策（探索期定下，执行方案细化）

- **MCP 传输**：v0 用 stdio（外部 agent 标准形态）；测试用 InMemoryTransports（P3 实证可行）
- **身份供给**：v0 全链路 header/flag 显式身份（X-Caller-User/Role；MCP 用启动参数身份），OAuth per-user 归 v1（DEC-6 #8 合规确认前本就不对外）——D 类假设，标注
- **服务清单**：`cmd/connectord`（M2）、`cmd/semanticd`（M3）、`cmd/signald`（M4）、`cmd/actiond`（M5）、`cmd/mcpd`（M6）、`cmd/dashboardd`（M7+静态前端）；账本=PG+internal/ledger 共享库（M1 不是独立进程——存储层与计算层分离，模块文档本就如此定义）
- **M5 状态持久化**：契约写「v0 不实体化」，但 e2e 可观测性与前端呈现需要持久面 → 偏差/触达落 actiond 自有表（同库独立 schema 前缀 action_*），**不入账本实体**（契约本意是不进 M1 实体模型）——D 类假设，交付说明标注
- **前端形态**：静态 HTML+原生 fetch，无框架（M7 契约取舍 3 一致）；身份以演示切换器注入（v0 dev 便利，红线：生产替换为真实身份源）
