# DDR-004：待输入 #6/#7/#8 未取回，相关 gate BLOCKED

- **状态**：open
- **偏离的设计**：`plan.md` 待输入表把 #6（首批试点项目五项信息）、#7（邮件接入范围）、#8（MCP 出口合规）作为 M0a/M1 的前置；三项均未取回，但 gate 正文没有降级判定。
- **实际**：`fixtures/project-alpha/` 是合成数据；`specs/` 是示例 Spec；无真实 PM 测试记录；无 infosec 出口结论。
- **影响**：召回/精度检查点、10 分钟 PM 任务、MCP 云侧开放、邮件 connector 均不可判为 PASS；fixture 只能验证机制，不能当指标验收。
- **处置**：在 `plan.md` 待输入表补「未取回时降级判定」列，相关 gate 标 **BLOCKED**（不是 SKIP/PASS）。取回人与时间仍未裁决，阻塞项不自行假设。
- **证据**：`scripts/verify-gates.sh` #5 输出 PARTIAL（出口清单待输入 #8）；`fixtures/` 与 `specs/` 内容。
- **推翻条件**：#6/#7/#8 取回事实后，更新该单状态为 accepted（降级判定不再需要）或 closed（gate 完成判定），并在 plan.md 决策记录新增对应 DEC。
