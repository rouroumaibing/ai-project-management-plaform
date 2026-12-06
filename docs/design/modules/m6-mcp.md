# M6 MCP 服务（外部 Agent 数据出口）设计文档

> 依据：vision §四.2、design.md C7、C2（MCP 规则）、plan.md DEC-6 / 待输入 #8 / 硬 gate #7。设计基线：docs/design v0.5。

## 1. 设计目的

DEC-6 已定：平台零内嵌 LLM，AI 外置经 MCP 消费——MCP 是外部 agent 获取/操作数据的**唯一出口**。当前系统无此出口，NL 查询（用户侧 agent）无从落地。本设计目的：提供只读优先、凭据 per-user 归因、返回数据带不可信标注、出口范围受合规确认约束的 MCP 工具集；写工具在三层前提满足前不开放。

## 2. 核心方案

一句话：**MCP 工具集 = 语义层的薄封装（P3：口径与看板一致）；每个请求带终端用户身份（禁共享 token），响应携带 freshness 与 untrusted 标注；出口白名单 = 合规确认范围（待输入 #8），白名单外不部署。**

请求处理流程（输入/处理/输出/责任方）：

```
① 外部 agent 发起 tool call，凭据 = 终端用户 OAuth 身份（per-user，网关校验无共享 token）
② 网关：身份归因（审计可到人）→ 出口白名单核对（部署范围 = #8 确认清单）
③ tool handler：把工具参数编译为 M3 QuerySpec/AggregateSpec
④ M3 执行（scope 裁剪、越权空结果+审计——语义层既有纪律，本层不重复实现）
⑤ 响应组装：结果行 + 每来源 freshness 标记（盲区可见）+
   untrusted=true 标注（title/value 类字符串字段源自资产复制，agent 对其的一切加工不自动可信）
⑥ 审计：MCP 网关记 actor（终端用户）/tool/参数摘要；与 M3 查询审计双轨可对账
```

## 3. 设计逻辑

**取舍 1：工具集薄封装语义层，而非新开查询路径。** 若 MCP 直连账本，口径与权限裁剪就有第二条实现（P3 被绕过）。代价是工具表达力受 QuerySpec 限制——NL 评测集（30–50 条）将验证表达力够不够，不够先扩 QuerySpec 而不是绕层。

**取舍 2：只读工具先行，写工具延迟开放（而非同时做）。** 写路径的三层前提（#8 合规确认 + C2 MCP 规则生效 + 渗透测试）未满足；且 v0 的 AI 价值主要在查询。开放写工具时纪律已定：默认 L3（受污染），运行时不判定受污染轴。

**取舍 3：untrusted 标注打在字段级而非响应级。** 数值/日期/枚举是归一化后的可信事实，标题/自由文本才是注入载体；字段级标注让 agent 侧的防护更精确，也使后续「哪些字段可放宽」成为可讨论的清单。

**工具调用状态机（网关视角，轻量）：**

```mermaid
stateDiagram-v2
    [*] --> authenticated: per-user OAuth 归因
    authenticated --> executed: 出口白名单命中 + 参数校验通过
    authenticated --> denied: 白名单外 / 参数非法（拒绝 + 审计）
    executed --> responded: 组装结果（freshness + untrusted 标注）
    responded --> [*]
    denied --> [*]
    note right of denied
      denied 与空结果可区分：denied 明确报错（工具协议层），
      而 scope 内无数据返回空集——语义层纪律的边界在本层之外
    end note
```

## 4. 核心数据结构

```go
// 工具注册表（只读 v0）
type ToolDef struct {
    Name       string   // list_entities / get_entity / search_signals / aggregate_metric / get_evidence
    InSchema   JSONSchema  // 参数契约（枚举/ID/日期，禁自由路径拼接）
    Compile    func(args Args) (QuerySpec, error)  // → M3
    Annotate   func(res Result) (AnnotatedResult)  // freshness + untrusted 字段级标注
}

type AnnotatedResult struct {
    Rows      []map[string]any
    FieldTrust map[string]bool  // 字段级 untrusted 标注
    Freshness []FreshMark
}
```

## 5. 接口定义

```go
/// 工具集注册：只读工具 v0 全量；写工具注册入口存在但被特性开关关闭（前提三层满足才开）
func RegisterTool(t ToolDef) error

/// 网关入口：归因 → 白名单 → 编译 → M3 → 标注 → 审计，单次调用全链路
func Invoke(ctx, userIdentity Identity, tool string, args Args) (AnnotatedResult, error)

/// 出口清单核对：部署时断言白名单与 #8 确认范围一致（gate，plan.md M1）
func VerifyEgressAllowlist() error
```

协作总结：agent 调 `Invoke` → 网关归因+白名单 → 编译为 M3 查询（裁剪在语义层）→ 字段级标注返回 → 双轨审计可对账。get_evidence 返回证据结构化投影（与 M5 同一投影规则），原文查看走「到源系统查看」指针。

## 6. 端到端验证与资源闭环

**端到端路径**（对应 M1 NL gate + M6 gate）：外部 agent（用户身份=张三）调用 aggregate_metric(risks_open_s0s1, dims=[project]) → 与 CLI/看板同参结果一致（三方一致 gate）→ 张三调用 get_evidence(signal-01) → 返回结构化投影 + untrusted 标注 + freshness（表格来源 stale 标记可见）→ 审计可归因到张三。**越权判定**：agent 以无 scope 用户身份查询私密项目 → 空集 + M3 审计；伪造他人身份 → OAuth 归因失败 denied。**出口判定**：`VerifyEgressAllowlist` 断言白名单 = #8 确认清单；#8 未通过时 MCP 仅内网 agent 可达（网络策略层）。

**资源闭环**：网关无状态（身份随请求），上游 OAuth 会话生命周期由 IdP 管理；对 M3 的调用复用其连接池；工具注册表随进程启动装载，无运行时泄漏面。

## 7. 设计自洽检查（非实现验收）

- 概念一致性：触达/scope/盲区/untrusted 沿用全局概念空间与 C7 表述 ✅
- 层次一致性：裁剪/口径/审计主责在 M3，本层只做归因、白名单、标注——不重复实现权限 ✅
- 接口完备性：白名单核对（VerifyEgressAllowlist）对应设计逻辑的出口约束 ✅
- 状态机完备性：authenticated/executed/denied 三态 + 非法事件（伪造身份/白名单外）去向明确 ✅
- 安全性：per-user 归因（硬 gate #7）、字段级 untrusted、写工具默认 L3 的注册位已预留 ✅
- 可靠性：网关无状态可水平扩展；语义层失败显式上抛不降级 ✅
- 可测试性：NL 评测集（30–50 条）即端到端用例集；三方一致可断言 ✅

## 8. 变更历史

| 日期 | 变更内容 | 原因 |
|---|---|---|
| 2026-12-05 | 初版 | 从 DEC-6、C7 与 plan.md M1 gate 落地为模块设计 |

## 9. 实现状态（as-built，2026-12-06）

> 本节只登记当前态，不修改 §1–§8 的 as-designed 正文；§4/§5 的 Go 签名保留为设计基线，偏差见 `../deviations/`。

| 项 | 状态 | 证据 / 落点 |
|---|---|---|
| MCP 服务栈 | 已实现（形态变更） | `mcp/aipmp/server.py` Python FastMCP 4.2.7，3 个只读工具；DEC-9 / DDR-002 |
| 身份归因 | 已实现（平台 token，非 IdP OAuth） | `authd` + `POST /auth/whoami`；每实例 `.env` 凭证；网关 strip 伪造头；DDR-002 |
| 工具→语义层 HTTP 薄接入 + untrusted/freshness 标注 | 已实现 | `mcp/aipmp/tests/test_server.py` 6 条；`scripts/smoke-mcp.sh` 与 curl 同参一致 |
| 写工具开放 | 未开放（硬 gate） | `WRITE_TOOLS_ENABLED=false`（默认）；`test_tools_are_readonly` |
| `VerifyEgressAllowlist` / 云侧 agent 开放 | 部分实现 | `internal/egress/policy.go` 默认拒绝 + `TestEgressDeny_*`；真实出口清单待输入 #8，云侧开放仍 BLOCKED（DDR-004） |
