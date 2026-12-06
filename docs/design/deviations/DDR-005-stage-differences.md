# DDR-005：阶段差与有意缩减集合

- **状态**：accepted
- **偏离的设计**：以下设计点仍是 as-designed 基线，当前实现与之不同，但属于孵化期阶段差，不按缺陷补做：
  - G7 M2 SPI：插件只实现 `Name/DisplayName/FetchAll/Fields` 两问；健康与 ACL 由 Syncer 承担；`detectDrift` 私有；无游标持久化。
  - G8 M3 结果不带 freshness：盲区走独立 `/connect/blindspots` 端点 + 前端横幅。
  - G9 M4 无 triaged 中间态；staleness 新建信号而非冻结既有信号；查询走 `semantic.QueryEntities`。
  - G10 M5 只到影子模式；真实触达/审批/撤回/更正/静默/可行动率报告未实现，符合「影子期零真实触达」硬 gate。
  - G11 M7 无渲染缓存；Spec 由 `-spec` 指向 Git 文件，无 `RegisterSpec`/`SetDefaultSpec`。
  - G12 UI 运行实现 3 页，PRD 7 页按迭代分层；轮询未实现。
  - G14 `ext` 注册表未实现：当前 `map[string]any` + `ledger/ext.go` 高频键访问器，无 schema 注册/类型校验、无关系表。
- **影响**：按设计正文找接口会找不到；接手者需用 §9 实现状态栏与证据定位当前态。扩展键按约定使用，不对外宣称注册制已落地。
- **处置**：用户已裁决「孵化期快速迭代，6 项阶段差不补实现」（见 `root-cause-cross-domain-analysis.md` §6 裁决三）；本次只登记偏差，不改设计正文。
- **证据**：`internal/connector/source.go`、`internal/semantic/`、`internal/signal/`、`internal/action/`、`internal/spec/spec.go`、`frontend/src/views/`；`scripts/smoke.sh`、`smoke-fe.sh`。
- **推翻条件**：待输入 #6 取回后若真实项目确实需要 triage、ext 类型校验或渲染缓存，单开 DDR 并排期，不修改本单历史。
