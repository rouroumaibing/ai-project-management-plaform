# 设计文档缺口分析（2026-12-06）

> 审计对象：`docs/design/` 全部 15 份文件（vision / design / plan / PMBOK8 对标 / UI PRD·DRD / modules README + 7 模块，共 2309 行）。
> 对照真源：`internal/` 7 包导出 API、`cmd/` 6 服务、46 个测试函数（含 8 个 TestMain）、`scripts/smoke.sh` 与 `scripts/smoke-fe.sh` 断言、README / docs/api.md / docs/review-2026-12-05.md / docs/automation-context.md。
> 方法：缺口分析协议的「真源消解 → 机械核对 → A/B/C/D 分流」；本报告是只读审计，**不改设计文档、不改代码**。
> 口径：原型 HTML（`ui/ai-pm-platform-UI-原型.html`）只核对导航与四态，未逐行审计视觉规格；`verify-prototype.js` 是校验脚本，不计入设计文档。
> 缺口定义：① 文档内部或文间矛盾；② 文档承诺与实现不一致且未登记；③ gate/验收无法执行或执行结果无处登记。设计明确「v0 不做」且已登记的事项不算缺口（如机会型风险、extracted 信号、真实触达——前提是文档标明阶段）。
> **处置更新（2026-12-06 同日）**：G2（库外锚定）、G3（MCP 身份）、G4（个人层访问日志）经用户裁决后已补实现，判定与证据见 `docs/design/root-cause-cross-domain-analysis.md` §8 与 `probes/exploration-triad.md`；G1 状态账本与 G5 待输入降级口径仍未落地。

## 结论先行

共 16 项缺口：**P0 五项**（影响安全 gate 判定与接手正确性）、**P1 六项**（设计-实现偏离未登记）、**P2 五项**（文档自洽与可执行性）。

最关键的不是某一处写错，而是**整套设计文档冻结在 2026-12-05 的「纯设计阶段」时点，而代码已走完 M1–M7 首轮实现**：七份模块文档的「设计目的」都在说「当前系统没有 X」，§7「一致性校验」全部自评 ✅，但没有任何一处记录「哪些已实现、哪些部分实现、哪些明确推迟、证据是哪个测试」。接手工程师按文档判断会得出「什么都没做」的错误结论，或反过来把未实现的安全 gate 当成已过。

---

## P0 — 影响安全 gate 与接手正确性

### G1｜无实现状态账本，模块文档集体停在写作时点

- **现象**：七份模块文档 §1 均写「当前系统无任何…」（如 m1-ledger.md:7「当前系统没有任何持久层」、m7-spec-dashboard.md:7「当前系统无呈现层」）；§7 一致性校验全项 ✅；§8 变更历史只有 2026-12-05 初版。
- **真源**：仓库已有 8 个提交（HEAD `8662ba1`）、46 个测试函数（含 8 个 TestMain）、2 个端到端冒烟脚本；README §M 编号映射已给出代码落点，但设计文档未回链。
- **影响**：接手者无法判断模块处于「设计完成待实现」还是「已实现待验收」；plan.md 的 6 条硬 gate 无一处状态/证据登记（哪些过、哪些没过、哪条测试证明）。
- **建议**：每份模块文档加固定小节「实现状态：已实现 / 部分实现 / 未实现（各附测试或 commit 证据）」；plan.md 加「硬 gate 状态表」（gate / 判定 / 证据文件 / 判定日期 / 判定人）。**不需要重写设计正文**，只加状态层。

### G2｜WORM 库外锚定：设计写了、README 声称有、实现没有

- **现象**：design.md B6 与 m1-ledger.md §3 定义 WORM 四层纵深，第 ③ 层「哈希锚定定期同步到库外只追加存储（对象存储保留锁）」，接口 `AnchorChain`；plan.md M0a 硬 gate #6 明写「库外只追加锚定」；README:58 甚至写「WORM 双层（触发器 + 哈希链 + 库外锚定）」。
- **真源**：`internal/ledger/` 无 `AnchorChain`、无对象存储客户端、无锚定配置；`AnchorChain` grep 命中 0。实际只有应用角色权限 + 哈希链 + 篡改测试（`TestTamperDetected_ByHashChain`、`TestWorm_AppRoleDeniedUpdateDelete`）。
- **影响**：硬 gate #6 按字面**未通过**，但计划链已推进到 M7；且 README 的三层混称「双层」进一步误导。若高权限攻击者改库内全链，当前无库外证据可对照。
- **建议**：二选一并写进 design.md B6 的决策记录——(a) 补锚定实现（选型 + 保留锁 + 定时任务 + gate 测试）；(b) 明确「孵化期暂缓库外锚定，M0a gate #6 拆成 2a 库内链已过 / 2b 库外锚定待做」，并把 README 改成真实表述。**不要留在模糊状态**。

### G3｜MCP 身份：设计 per-user OAuth，实现是进程级 `-user` flag

- **现象**：m6-mcp.md §2① / §4 状态机 / §6 端到端路径以「终端用户 OAuth 归因」为前提；design.md C7 纪律 3 与 plan.md 硬 gate #7 把 per-user 凭据列为**不可让步**；vision 红线 #7 同理。
- **真源**：`cmd/mcpd/main.go:19-21` 用 `-role` / `-user`（默认 `external-agent`）/ `-projects` 启动参数固定身份；无 OAuth/IdP 集成。`internal/mcpserver` 有字段级 `Untrusted` 标注与写工具开关（`writeToolsEnabled=false`），这部分符合设计。
- **影响**：当前 stdio 部署下所有工具调用归因到同一进程身份，个人层访问日志（C6 ⑤）、权限裁剪（P6）、100% 可审计（P7）三项设计的**前提不成立**；设计文档没写「开发/演示用 flag，生产必须接 IdP」的过渡边界，也没界定 stdio 内网 agent 是否属于 #8 允许范围。
- **建议**：在 m6-mcp.md 增加「身份注入的两种部署形态」：dev/demo = flag 固定身份（明确标注不满足硬 gate #7，禁止用于个人层数据）；prod = per-user 凭据方案（IdP / token 传递路径 + 审计字段）。同时在 plan.md 硬 gate #7 注明当前判定为「未过」。

### G4｜个人层访问日志：设计有 C6 ⑤ / 接口、实现与 UI 均缺位

- **现象**：design.md C6 ⑤ 要求「个人层访问写日志，且被访问人可查」；m3-semantic-layer.md §5 定义 `LogPersonalAccess`；plan.md M1 硬 gate 明列；DRD 附 A 要求「访问日志『被访问人可查』接口」实现前对齐。
- **真源**：`grep -i personal_access|access_log` 在 `internal/`、`cmd/`、`frontend/src/` 命中 0；无对应 API、无页面、无测试。
- **影响**：直属主管查看个人任务明细的结构性利益冲突**没有技术制衡**；这不是「未完成的功能点」，而是红线 #6 的配套机制缺席。
- **建议**：补一份最小接口/数据设计（谁写、写什么、被访问人如何查、与 per-user 身份的依赖），并把 plan.md M1 gate 标为未过；若孵化期有意推迟，必须写成显式决策（含风险接受人）。

### G5｜三个待输入全部悬空，但 gate 以它们为前提且无降级路径

- **现象**：plan.md 待输入 #6（首批试点项目）、#7（邮件接入范围）、#8（MCP 出口合规）全部未取回；但 M0a 写「从第一轮就开始用（只读）」、M1 写「NL 评测集 30–50 条」、M6 写「NL gate」。
- **真源**：`fixtures/project-alpha/` 是合成数据，无真实项目接入；`specs/` 是示例 Spec；没有 #6 的五项信息，也没有 #8 的 infosec 结论。
- **影响**：召回/精度检查点、10 分钟 PM 任务、MCP 云侧出口三项 gate **当前不可执行**，而文档没有写「未取回时用 fixture 代替、只验机制不验指标」的降级口径——容易把 fixture 演示当成 gate 通过。
- **建议**：在 plan.md 每个待输入行补「未取回时的降级判定」；把依赖它们的 gate 显式标为 BLOCKED（不是 SKIP/PASS）。

---

## P1 — 设计承诺与实现偏离，未登记

### G6｜M1 存储模型：表名与 API 大幅改名，部分范围缩减

| 设计（m1-ledger.md §4/§5） | 实现（`internal/ledger/`） | 判定 |
|---|---|---|
| `entity_transition` 表 | `field_history` 表 | 改名或范围缩减，无对照说明 |
| `AppendEntity`（内含状态机校验） | `CreateEntity` + `UpdateEntityStatus` | 写入口拆成两个，状态机校验位置未文档化 |
| `AuditAppend` | `AppendAuditEvent` | 改名 |
| `EntityAt` 返回信封 | `QueryAt` 返回 `map[string]string` | 返回契约缩减 |
| `VerifyAuditChain(fromSeq)` | `VerifyAuditChain()` 无起点参数 | 接口签名不一致 |
| `AnchorChain` | 无 | 见 G2 |
| `ext` 注册 schema（B1 #3） | `map[string]any` + 访问器 | 注册表缺失（见 G14） |

- **建议**：在 m1-ledger.md §8 加「实现对照表」列明每项是等价改名 / 有意缩减 / 待补，避免接手者以为设计未实现。

### G7｜M2 SPI 从「四必答」缩为「两必答」，断点续传无落点

- **现象**：m2-connector.md §4 定义 `Pull/Health/Schema/ACL` 四问与 `Cursor` 断点续传、§5 `ResolveIdentity` 人工裁决、`DetectSchemaDrift` 导出接口。
- **真源**：`Source` 接口只有 `Name/DisplayName/FetchAll/Fields`；源码注释自己写「四必答中的两问，健康与 ACL 由 Syncer 承担」——与设计 §4 直接矛盾；`detectDrift` 是私有方法（功能有，接口无）；`ResolveIdentity` 无导出（身份冲突通过 `UpsertIdentity` 落 conflict 状态，但无裁决入口）；无游标持久化。
- **影响**：接手者不知道「框架承担」是有意架构调整还是实现删减；新增来源插件时按哪份契约写没有答案。
- **建议**：更新 m2-connector.md §4 的接口定义，或加「实现对照 + 插件作者指南」明确插件只需实现两问、其余由 Syncer 负责。

### G8｜M3 查询结果缺 freshness 标记，口径与设计不一致

- **现象**：m3-semantic-layer.md §4 `Result{Rows, Freshness}`、§2⑤「返回每个字段的数据新鲜度标记」。
- **真源**：`Engine.Query` 返回 `[]ledger.EntityRow`（无 Freshness 字段），`Aggregate` 返回 `int`；盲区通过独立 `/connect/blindspots` 端点与前端横幅呈现，`smoke-fe.sh` 断言此端点。
- **影响**：语义层「单一出口带新鲜度」的契约变成「语义层 + 旁路端点」，消费方需自己拼接；设计未登记这个退化。
- **建议**：二选一——把 Freshness 加回 Result（改实现），或在 m3 文档写明「盲区经独立端点呈现，语义层结果不自带标记」并说明为何不破坏盲区可见性。

### G9｜M4 信号状态机与实现不一致

- **现象**：m4-signal-engine.md §3 定义 `new → triaged → confirmed/dismissed`，并有 `stale_frozen` 冻结既有信号；§5 `ListOpenSignals` 接口。
- **真源**：实现中 `ConfirmSignal` / `DismissSignal` 直接从 new 转移（无显式 triaged 状态）；`DetectStaleness` 是**新建** staleness 信号而非冻结既有信号；无 `ListOpenSignals`（查询走 semantic.QueryEntities）。
- **影响**：未处置列表的口径、计时冻结语义、可行动率分母来源都与设计不同；接手者按文档找 triage 接口会找不到。
- **建议**：在 m4 文档标明「v0 实现无 triaged 中间态；staleness 以独立信号呈现，未做既有信号冻结」，并对照 D1/D2 度量说明分母实际取自哪里。

### G10｜M5 只实现影子模式，但文档没有「实现阶段」栏

- **现象**：m5-action-layer.md 定义了 `Dispatch / Approve / Withdraw / Correct / Mute / ActionableRateReport` 全套接口与真实触达流程。
- **真源**：实现有 `EvaluateRules / Transition / DispatchShadow / ListTouchpoints / ClassifyLevel`；真实发送、审批、撤回/更正/静默、可行动率报告均无（grep 命中 0）。这与 plan.md「影子期零真实触达」的硬 gate **一致**，是有意延迟。
- **缺口性质**：不是「没做」，而是**文档没写「已实现到影子模式、真实触达待 M3 前提满足」**，也没写可行动率当前无数据源（D2 阈值仍是占位）。
- **建议**：在 m5 文档加实现状态栏（同 G1），并把 D2 的「影子期数据校准」标为未开始。

### G11｜M7 三处偏离：前端工程化决策未入设计、接口缺位、缓存未实现

- **取舍 3 冲突**：m7-spec-dashboard.md:29 写「v0 服务端渲染，无前端框架依赖」；实际已落地 `frontend/`（Vite + Vue3 + TS SPA），`/render` SSR 保留为 iframe 嵌入。前后端分离是一次有意的架构决策（commit `9f385dd` / `013afe5`），但**设计文档无 DEC 记录、无取舍说明**。
- **接口缺位**：`RegisterSpec` / `SetDefaultSpec` 无实现（grep 0）；Spec 登记目前靠 `-spec` 启动参数指向 Git 文件，符合「Git 唯一真相源」但与设计接口不一致。
- **缓存缺位**：§6 要求缓存键 `(spec hash, viewer scope, freshness)`，实现无缓存（每次请求重渲染）。
- **建议**：新增 DEC-8「前端独立工程 + SSR 保留」记录取舍（含为何不违背 P3）；m7 §5 改成本地 `-spec` 加载路径；缓存需求标为「v0 未实现，渲染无状态——不算正确性缺口，但性能口径需更新」。

---

## P2 — 文档自洽与可执行性

### G12｜UI 7 页 Must-have 与运行实现 3 页的差距未登记

- PRD §4 列 7 页，DRD §1 固定 5 项导航；实际 `frontend/src/views/` 只有 Workbench / Signals / Board 三页，「审批与触达」「设置」无页面，实体详情/证据回放未独立成页（并入 Signals）。
- README:50 已标注「原型是设计交付物，运行实现以 frontend/ 为准」，但 PRD/DRD 自身没有「本版实现覆盖 3/7 页」的状态标注；DRD 附 A 的三项待对齐契约中，「访问日志被访问人可查」（见 G4）与「MCP untrusted 在 UI 呈现」仍未对齐（grep 0）。DRD §4「列表轮询 30–60s」仍标【待确认】，前端目前一次性 fetch。
- **建议**：PRD §4 加「实现覆盖」列；DRD 附 A 改为对齐状态表。

### G13｜M 编号双义 + 各模块「当前系统」按写作时点描述，互相矛盾

- 模块 M1–M7（设计里程碑）与迭代 M0a–M3（孵化节奏）同用 M 前缀；README 有映射表，三份核心设计文档无交叉引用。
- 更具体：m4 §1 写「当前系统只有账本（M1）与来源（M2）」，m5 §1 写「当前系统有信号（M4）但…」，m7 §1 写「当前系统无呈现层」——三句话描述的是三个写作时点，并列读会自相矛盾。
- **建议**：统一把 §1 的「当前系统…」改为「本模块要解决…」，现状统一移入 G1 的实现状态栏；vision/design/plan 头部加一行「M 模块编号↔迭代编号见 README」。

### G14｜`ext` 注册表与关系模型无落点

- design.md B1 #3「扩展字段需注册 schema（名称/类型/语义/版本）」、B2 `ext` 为 `{name,value,schema_ref,version}`；实现是 `map[string]any` + 高频键访问器（ledger/ext.go）。
- design.md B4 关系模型含 `linked_entities`、`initiative.requirements[]`；entity 表无这两列，无关系表。
- **影响**：「薄核心 + 无限扩展」这一核心设计只落了一半——扩展值能存，扩展 schema 不能注册、无法校验类型/版本；五实体关系只能靠 application 层的字段约定。
- **建议**：要么补注册表设计与实现，要么在 design.md B1 #3 标为「v0 未实现，扩展键按约定使用（已收口至 ledger/ext.go）」，避免对外宣称注册制已落地。

### G15｜验收口径存在但不可执行 / 无责任人

- M0a 召回检查点：样本仅 2–3 条已知风险，但未写具体执行方法（谁提供清单、如何判定「抓到」、记录在哪）。
- D2 可行动率：`>30%` 是厂商博客经验值占位，影子期数据未开始收集；M3 触发前提「可行动率过校准线」无法判定。
- M1「非前端 PM 从 Spec 生成看板 ≤10 分钟」：无真实 PM 测试记录、无测试脚本。
- m3 §6 的 EVM（SPI/CPI）派生指标扩展用例：设计里写「可在 M1/M3 落地后直接执行」，实际未执行、无测试。
- **建议**：每个检查点补「执行人 / 输入数据 / 记录位置 / 当前状态」四列，统一收进 plan.md 的 gate 状态表（G1）。

### G16｜文档自评可信度与变更历史失同步

- 七份模块文档 §7「一致性校验」全部 ✅（含「接口完备性 ✅」「安全性 ✅」），但 G2/G4/G6/G7/G8/G11 显示多处接口缺失或偏离——这些 ✅ 是写作时的设计自洽声明，不是实现验收结论，读者极易误读。
- §8 变更历史停在 2026-12-05 初版；而 `docs/review-2026-12-05.md` 已记录 P0/P1 修复、`docs/api.md` 已更新统一身份与 Spec 来源、commit `6a5ec60`/`8662ba1` 改了语义层身份注入与 spec 加载——模块文档未回链这些变化。
- **建议**：§7 标题改为「设计自洽检查（非实现验收）」；§8 加一行「2026-12-06 实现状态对齐：见本报告」并链到 review 报告与相关 commit。

---

## 建议补齐顺序（只补文档，不改代码）

| 序 | 动作 | 落点 | 为什么先做 |
|---|---|---|---|
| 1 | 加「实现状态栏 + gate 状态表」 | 7 份模块文档 §8 + plan.md | 一次解决 G1/G10/G15/G16 的根因，接手成本立刻下降 |
| 2 | 裁定 WORM 库外锚定（补实现 or 显式暂缓） | design.md B6 + README:58 + plan.md gate #6 | 安全硬 gate，当前声称与事实不符（G2） |
| 3 | 写 MCP 双部署形态与身份注入边界 | m6-mcp.md §2 + plan.md gate #7 | 硬 gate #7 当前未过，需明确 dev/prod 分界（G3） |
| 4 | 补个人层访问日志最小设计或显式风险接受 | design.md C6 ⑤ + m3 §5 + DRD 附 A | 红线配套机制缺席（G4） |
| 5 | 接口对照表 + 待输入降级口径 | m1/m2/m3/m4/m7 §8 + plan.md 待输入表 | 消除实现对照的认知成本（G5–G9/G11） |
| 6 | UI 覆盖率、术语统一、ext 注册表现状 | PRD/DRD + 模块 README + design.md B1 | 文档自洽（G12–G14） |

## 分流说明（缺口分析协议）

- **A 类（AI 自取，已在本轮完成）**：读 15 份设计文档、7 包 API、46 个测试函数（含 8 个 TestMain）、2 个冒烟脚本、README / api.md / review / automation-context，做机械核对与交叉验证。
- **B 类（需人拍板，未在本轮提问）**：G2 的「补锚定 or 显式暂缓」、G3 的生产 IdP 方案、G4 的风险接受人、G5 三个待输入的取回。这些会改变安全 gate 的判定与授权范围，**不自行假设**，待下一轮集中确认。
- **C 类（运行时探针，本轮证据不足）**：三个待输入对应的真实项目/合规结论无法靠运行探测取得，不构造假数据冒充 gate 通过。
- **D 类（低风险默认假设，供事后确认）**：本报告把「影子模式只实现到 DispatchShadow」视为有意阶段延迟而非缺函；把 stdio 内网 agent 视为 #8 合规确认前的允许部署形态；把 fixture 数据视为机制验证而非指标验收。这三条若与你的意图不符，请指出，我改判定。

## 复核命令（本报告结论的证据入口）

```bash
git log --oneline -8
grep -rn '^func [A-Z]\|^func ([^)]*) [A-Z]' internal/ledger internal/semantic internal/signal internal/action internal/spec
grep -rn 'AnchorChain\|LogPersonalAccess\|RegisterSpec\|SetDefaultSpec\|VerifyEgressAllowlist' internal cmd   # 应为空
grep -n 'user :=\|role :=' cmd/mcpd/main.go
grep -rh '^func Test' internal/*/*_test.go | sort
```
