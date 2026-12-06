# FastMCP 切换：缺口分析与裁决（2026-12-06）

## 1. 真源消解（不重复问人）

| 议题 | 真源 | 结论 |
|---|---|---|
| 是否切 Python | 用户本轮裁决 | 切，目标是 FastMCP 生态能力 |
| MCP 如何取数 | 用户本轮裁决 + `AGENTS.md` 规则 3「语义层是唯一出口」 | HTTP 薄接入 `/api/*`，不直连 DB、不另开查询路径 |
| 工具范围 | `docs/design/modules/m6-mcp.md` §2/§5 | 三个只读工具；写工具注册位保留但关闭 |
| 身份来源 | `docs/api.md` §身份认证、plan.md gate #7 | `.env` 实例凭证 → whoami 交换 → Bearer 透传，禁共享 token |
| 字段可信标注 | `m6-mcp.md` 取舍 3 | 字段级 `untrusted`，title/自由文本为 true |

## 2. 分流结果

- **B 类（人提供）**：已在上一轮集中提问并裁决——目标 = FastMCP 生态能力；接入 = HTTP 薄接入。无剩余阻塞项。
- **C 类（运行时发现）**：全部转成探针并已执行完毕，证据见 `probes/exploration-fastmcp.md`：FastMCP 版本/API 行为、平台 HTTP 真实响应、httpx 缺失、stdio 日志通道。
- **A 类（AI 自取）**：现有 Go MCP 代码、e2e 引用点、Makefile gate、README/docs 引用均已 grep 定位。
- **D 类（默认假设，不阻塞，事后确认）**：
  1. 工具名与核心 IO 字段保持旧契约，避免破坏 `docs/api.md` 与前端；
  2. 默认 stdio，可选 `--transport http`（FastMCP 原生能力，不在 v0 强制启用）；
  3. 进程日志全部写 stderr；
  4. 写工具开关 `WRITE_TOOLS_ENABLED=false` 默认关闭；
  5. 依赖用 `pyproject.toml` + `uv.lock` 锁定，`httpx` 显式声明。

## 3. 双向钢人裁决记录（仅记录会改变范围的项）

**裁决：Go 侧 mcpserver 删除，e2e 改为平台 HTTP 契约断言，不做 Go+Python 双份并存。**
- 最强正方：单份工具定义避免漂移；`AGENTS.md` 规则 3 要求唯一出口；用户选的是「全量切 Python」而非「并存」。
- 最强反方：Go e2e 失去对 MCP 工具本身的端到端断言；Python 侧测试若不足，三方一致性 gate 会退化。
- 裁决理由：把断言拆成两层——Go e2e 继续断言语义层 HTTP 契约（口径/权限/审计），Python pytest 断言「工具 → HTTP 参数映射 + untrusted/freshness 标注」。两层合起来覆盖原三方一致 gate。
- 推翻条件：若 Python 侧无法对真实平台起服务跑测试，则需恢复 Go 侧契约测试作为兜底。

## 4. 风险与待确认（非阻塞）

1. Python 工具链进入仓库后，交付 gate 从三道变四道（`mcp-verify`）。
2. `internal/e2e/e2e_test.go` 中 MCP 段改为 HTTP 断言后，原「MCP 与语义层同参一致」不再由 Go 测试直接覆盖，由 Python 测试补位。
3. 生产环境 Python 运行时/依赖安装方式未定（当前只保证本地 uv 可复现）。
4. FastMCP Gateway 托管属于该生态的可选部署形态，本轮不接入（需要账号与外网入口，属后续部署决策）。
