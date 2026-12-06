# DDR-003：个人层访问日志补实现

- **状态**：closed
- **偏离的设计**：`design.md` C6 ⑤ / `m3-semantic-layer.md` §5 `LogPersonalAccess` / `plan.md` M1 gate：个人任务明细访问写日志且被访问人可查；审计时文档与代码均无实现。
- **实际**：`personal_access_log` 表 + 审计链同步写入；`semantic.Engine.Query` 唯一出口记录访问；`GET /api/access-log?subject=` 仅被访问人本人可查，他人 403；前端有访问记录页与登录门。
- **影响**：直属主管查看个人明细的结构性利益冲突有技术制衡；日志依附 per-user 身份，共享 token 下失效（见 DDR-002）。
- **处置**：用户 2026-12-06 裁决「补实现」，已落地。
- **证据**：`TestPersonalAccess_LoggedAndSubjectScoped`、`TestPersonalAccess_ExecDoesNotLog`；`scripts/smoke.sh` 中本人可查 + 他人 403 断言；迁移 `004_identity.sql`。
- **推翻条件**：若个人层可见性规则变更（DEC-2），重开评审而非直接改日志语义。
