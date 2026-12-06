# DDR-006：生产部署形态（对象锁 / IdP / Python 运行时 / Gateway）

- **状态**：open
- **偏离的设计**：`design.md` B6 对象存储保留锁；`m6-mcp.md` per-user OAuth 与网关无状态水平扩展；`plan.md` 硬 gate #6/#7 的生产形态。
- **实际**：锚定目录是本地路径；认证是 Bearer token（无 IdP 交互登录）；MCP 是 Python stdio 进程，运行时形态未定；FastMCP Gateway 托管未接（需账号 + 外网入口）。
- **影响**：本地 gate 全绿不等于生产安全态势成立；对象锁、IdP 归因、Python 进程隔离需在部署前收敛。
- **本轮补充**：已落地 `internal/deploy/config.go`、`cmd/deploycheck`、`deploy/*.env.example`，生产 profile 缺 IdP/CORS 或 s3 后端缺对象锁即 fail-fast；这只校验配置形状，不代替生产选型或凭据。
- **处置**：本轮不假设生产选型。部署前由人拍板：对象存储保留锁方案、IdP 或继续平台 token、Python 运行时（常驻 stdio / Gateway）、出口清单（#8）。
- **证据**：`README.md` 认证/MCP 段；`cmd/anchorctl`；`mcp/aipmp/README.md`；`scripts/verify-gates.sh` 的 PARTIAL 输出。
- **推翻条件**：任一项拍板并实施后，本单对应条目转 closed；若审计发现生产已用本地目录形态，立即重新 open 并停止对外服务。
