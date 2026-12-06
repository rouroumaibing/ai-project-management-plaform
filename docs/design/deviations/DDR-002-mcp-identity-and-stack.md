# DDR-002：MCP 身份改为平台 token；实现栈改为 Python FastMCP

- **状态**：accepted
- **偏离的设计**：`m6-mcp.md` §2/§3/§4/§5 描述 per-user OAuth、Go `ToolDef`/`Invoke`/`VerifyEgressAllowlist` 签名；`plan.md` 硬 gate #7 要求 per-user 凭据。
- **实际**：身份经由 `authd` + 平台 token（`POST /auth/whoami`，DB 只存 SHA-256），每 MCP 实例用自己 `mcp/aipmp/.env` 凭证登录；网关 strip 伪造头后注入可信身份。工具栈全量切 Python FastMCP 4.2.7（`@mcp.tool`，stdio），HTTP 薄接入 dashboardd `/api/*`，不构造 `X-Caller-*`。`VerifyEgressAllowlist` 无实现（待输入 #8 阻塞）。
- **影响**：审计可归因到平台身份实例，不再是进程级 `-user` flag；共享 token 禁止。设计文档的 Go 签名与 OAuth 文本保留为 as-designed 基线，当前态以状态栏为准。
- **处置**：用户 2026-12-06 裁决「平台支持身份认证，MCP 用对应身份认证登录，凭证落 .env，上库 .env.example」；随后裁决全量切 Python FastMCP、HTTP 薄接入。生产 IdP 交互登录与 Gateway 托管未做，见 DDR-006。
- **证据**：`TestAuthenticateRemote`、`TestSeedUsersAndAuthenticate`、`TestPersonalAccess_LoggedAndSubjectScoped`；`mcp/aipmp/tests/test_server.py` 6 条；`scripts/smoke-mcp.sh`；`scripts/verify-gates.sh` #7。
- **推翻条件**：若 #8 结论禁止云侧 agent 读取账本衍生数据，MCP 收缩内网、NL 路径挂起；若生产要求 IdP 交互登录，新开 DDR 并升级 gate #7 判据。
