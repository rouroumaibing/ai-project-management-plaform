# 偏差单索引（DDR）

> 三态分离：设计正文 `docs/design/`（as-designed，只增不改）｜状态栏 `docs/design/modules/*.md` §9（as-built）｜测试与 gate 证据 `internal/*/*_test.go`、`scripts/verify-gates.sh`（as-tested）。
> 偏差单记录「设计与实际不一致」的事实、状态与处置；**授权偏差不等于修改基线**。

| 编号 | 主题 | 状态 | 关联 gate / 缺口 |
|---|---|---|---|
| DDR-001 | WORM 库外锚定从「无实现」到「本地目录锚定」 | closed（本地形态） | gate #6 / G2 |
| DDR-002 | MCP 身份改为平台 token；实现栈改为 Python FastMCP | accepted | gate #7 / G3 |
| DDR-003 | 个人层访问日志补实现 | closed | M1 gate / G4 |
| DDR-004 | 待输入 #6/#7/#8 未取回，相关 gate BLOCKED | open | M0a/M1 / G5 |
| DDR-005 | 六项阶段差 + ext 注册表未落地的有意缩减 | accepted | G7–G12 / G14 |
| DDR-006 | 生产部署形态（对象锁 / IdP / Python 运行时 / Gateway） | open | gate #6/#7 残余 |
| DDR-007 | 阶段差全量实现，安全开关默认关闭（supersede DDR-005） | accepted | M1–M7 / G7–G14 |

状态流转：`open → accepted（带理由）→ waived（带批准人/有效期）→ closed（补实现后）`。推翻已有裁决时新开 DDR，不改写旧单正文。
