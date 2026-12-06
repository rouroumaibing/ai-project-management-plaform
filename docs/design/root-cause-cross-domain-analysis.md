# 缺口的第一性原理归因与跨领域最优解（2026-12-06）

> 输入：`gap-analysis-2026-12-06.md` 的 16 项缺口。
> 方法：先质疑诊断本身（16 项是否真是 16 个问题）→ 5 Whys 追到根因 → 跨领域找成熟先例 → 收敛成可执行机制。
> 性质：只读分析，**不改设计文档、不改代码、不提交**。跨领域来源标注在 §3 与 §6。

## 0. 结论先行

**16 项缺口不是 16 个问题，是 1 个根因的 16 种表现，其中约 6 项是我上一轮的诊断错误——拿「目标态设计」当「当前态规格」验收，把「阶段差」记成了「缺陷」。**

根因一句话：**设计文档承载了四种生命周期完全不同的信息（决策 / 契约 / 验收 / 现状），却没有任何机制让它随代码同步——它是「愿望的载体」，不是「约束的执行者」。**

最优解不是补 16 处文档，而是建立三个轻量机制 + 一条元规则，且这三个机制可以直接复用本平台自己已经设计好的概念（偏差对象、水平触发、可行动率），不需要引入外部重流程：

- **元规则**：每条硬规则必须指名一个「违反时会失败的测试」；指不出 = 愿望，不是约束。
- **机制 A｜三态分离**：as-designed（设计文档，只增不改）/ as-built（代码 + 状态栏）/ as-tested（测试 + gate 证据），三者各自持有真相，不互相复制。
- **机制 B｜偏差单（DDR）**：实现偏离设计时开偏差单，状态可流转（open→accepted/waived→closed），设计正文**不编辑**——与 ADR「只增不改、superseded 而非覆盖」同构。
- **机制 C｜Gate 证据化**：7 条硬 gate 各绑定一个可执行 fitness function；硬 gate = 每次提交的 constraint，迭代检查点 = 周期性 fitness function。

---

## 1. 先质疑诊断：16 项里有 6 项是「阶段差」，不是缺陷

这是我上一轮分析的问题定义错误，必须先纠正，否则会按错误的清单去「修文档」：

| 上一轮编号 | 上一轮判定 | 第一性原理复核 | 修正后判定 |
|---|---|---|---|
| G7 M2 SPI 四问→两问 | 接口缩水 | 源码注释自述「四必答中的两问，健康与 ACL 由 Syncer 承担」——这是架构职责归位，不是删减；插件作者的契约变简单了 | **设计演进未登记**（阶段差） |
| G8 M3 结果无 Freshness | 契约退化 | 盲区功能在（独立端点 + 前端横幅 + smoke 断言），只是出口形态不同；影子期没有消费方需要结果自带 freshness | **形态差异**（阶段差） |
| G9 M4 无 triaged 中间态 | 状态机不一致 | 影子期不产生对外处置压力，显式 triage 态没有消费者；`staleness` 新建信号是可行简化 | **阶段差**（需确认是否 v1 补） |
| G10 M5 无真实触达 | 接口缺位 | plan.md 硬 gate 明写「影子期零真实触达」——**实现符合 gate**，不是缺陷 | **有意阶段延迟**，不算缺口 |
| G11 M7 无渲染缓存 | 缓存缺位 | v0 渲染无状态，性能未成为问题；缓存是优化，不是正确性 | **阶段差** |
| G12 UI 3/7 页 | 页面缺口 | PRD 页面按迭代分层（M0a/M1/M2/M3），README 已标注原型 vs 实现——这是迭代节奏，不是漏做 | **迭代节奏**（但 PRD 应加覆盖列） |

**收敛后真问题只有 4 项 + 1 个元问题**：

- **G1（元问题）**：没有实现状态账本 / gate 证据登记——所有其他问题的可见性都依赖它。
- **G2（安全）**：WORM 库外锚定只写在文档，README 还误称「双层」。
- **G3（安全）**：MCP per-user 身份是硬 gate，实现是进程级 flag。
- **G4（安全）**：个人层访问日志（红线 #6 配套机制）全缺。
- **G5（流程）**：三个待输入悬空，相关 gate 无 BLOCKED 判定。

> 这就是第一性原理的价值：如果按 16 项去「补文档」，会花大量笔墨解释阶段差，而真正的 4 项安全/治理问题反而被淹没。**问题是问法错了，不是答案不够细。**

---

## 2. 5 Whys：追到最本质的一层

**Why 1**：为什么会出现 G2/G3/G4 这类「设计写了、声称过了、实际没有」？
→ 因为 gate 的判定是文档里的一行 ✅，不绑定任何可执行证据。

**Why 2**：为什么会允许 ✅ 脱离证据？
→ 因为设计文档同时是「决策记录」「接口契约」「验收清单」「现状描述」。这四种信息的**变更频率和生命周期完全不同**：
- 决策：低频、不可变（改了就丢失「当时为什么」）
- 契约：中频、需机器校验（签名变了消费方立刻要知）
- 验收：每次变更都要跑（_bit rot 的第一道防线_）
- 现状：高频、应从代码自动生成（人工维护必然滞后）

把它们塞进同一份 markdown，任何一类发生变化都要手动同步另外三类。**腐化不是意外，是结构决定的必然**。

**Why 3**：为什么没人同步？
→ 因为文档是 **pull 型**：它躺在 `docs/design/` 里等被读，而改代码的人（或 AI）不会被推到它面前。搜索结果里对 ADR 的通病描述几乎逐字命中本项目：「ADRs work for the retrospective reader but are pull, not push: the record sits in a folder waiting to be found, and the person about to violate a decision is usually the one who doesn't know the record exists.」（getlockstep.dev, 2026）

**Why 4**：为什么 pull 型文档在孵化期尤其危险？
→ 因为 DEC-7 明确「快速迭代」，代码推进速度远高于人工文档同步速度；而 `automation-task-execution` skill 的沉淀纪律只覆盖**踩坑条目**（`automation-context.md`），没有覆盖**设计状态同步**——每次修完代码，沉淀的是「环境变量怎么写」，不是「哪条设计偏离了」。

**Why 5（本质）**：为什么设计文档没有变成约束？
→ 因为**平台没有把自己的核心机制用在自己身上**。这个平台的设计核心是 P4「期望状态规则 + 偏差对象 + 水平触发」——「只要偏差未消除就持续在册」。但设计文档与代码的偏差（as-designed vs as-built）**恰恰是一个典型的偏差对象**：它没有对象化、没有水平触发、没有可行动率度量。

> **本质**：一个有成熟闭环设计的平台，自己的设计治理却是开环的。偏差被写进一份 audit 报告（本书面上的 gap-analysis），然后就没有然后了——没有 owner、没有状态机、没有下次变更时的自动提醒。这才是 16 项缺口的真正根因。

---

## 3. 跨领域先例：同类问题怎么被解决

| 领域 | 成熟方案 | 关键机制 | 对本项目的直接启示 |
|---|---|---|---|
| **配置管理**（EN 9223-102 / NASA / ECSS） | as-designed / as-built / as-tested 三态分离 | 「证据只对它所代表的配置有意义」；差异必须登记为 deviation / waiver，**不能改基线来消除差异**；授权处置 ≠ 配置实际 | G2/G3/G11 应开偏差单，不应改设计正文；测试通过只证明 as-tested 的配置，不证明 as-designed 已实现 |
| **架构决策**（ADR，Nygard 2011） | 只增不改的日志 | accepted 的记录不编辑；推翻用新 ADR 标 `superseded`，旧记录保留；小团队 1–2 页、和代码同仓 | DEC-1..8 应升格为一等 ADR（含替代链）；M7 前端工程化写成 DEC-8 superseding M7 取舍 3，而不是删掉取舍 3 |
| **演进式架构**（Ford/Parsons/Kua 2017） | Architecture Fitness Functions | 原话：「If you can't point at the test that fails when the rule breaks, you've written a wish, not a constraint」；**constraint**（每次提交）与 **fitness function**（周期性趋势）两种时间尺度 | 7 条安全硬 gate = constraint（每次提交跑）；召回/精度/可行动率 = fitness function（周期性）。§7 的 ✅ 是 wish，必须降级为「设计自洽检查」 |
| **契约测试**（Pact / CDC） | 消费方驱动契约 | 契约由消费方持有，CI 中双方验证；不靠提供方文档自述 | `docs/api.md` 的契约应由前端/冒烟断言反向驱动，而不是先写文档再人工核对 |
| **合规审计**（SOC 2 / ISO 27001） | control effectiveness evidence | 不是「我们有政策」，而是「政策在上周期被测试且通过」；证据有时间戳与责任人 | gate 状态表 = control evidence register：判定 / 证据路径 / 日期 / 判定人，四列缺一不可 |
| **精益产品** | 假设账本 | 假设有状态（待验证/验证中/已证伪/已证实）+ 证据链接，不允许「待输入」永久挂起 | 待输入 #6/#7/#8 与 D2 阈值占位进入假设账本，附 BLOCKED 降级口径 |
| **渐进交付**（feature flag） | 特性生命周期状态机 | dev → shadow → canary → GA，状态存在配置里，不由文档声明 | M5 影子模式的状态应在代码/配置里显式可见（当前 `shadow=true` 只存在于 smoke 启动参数） |
| **医疗记录** | 原始观察 vs 解读分离 | 原始记录不可改，解读可更新、带作者与时间 | 设计决策（原始）vs 实现状态（解读）分文件；不要在决策正文上打补丁 |

**跨领域共识**（抽掉行业外壳后剩下的共同结构）：
1. **意图与事实分仓**（as-designed ≠ as-built；决策 ≠ 状态；观察 ≠ 解读）。
2. **偏差显式化，不抹平**（deviation / superseded / 处置决定，三条独立记录）。
3. **约束必须能失败**（测试 / fitness function / 控制有效性测试），否则只是愿望。
4. **只增不改**（日志型记录保留历史，变更靠新记录 + 状态流转）。

---

## 4. 最优解：三机制 + 一条元规则

### 元规则（写进 AGENTS.md）

> **每条安全硬规则必须指名一个「违反时会失败的测试/脚本」；指不出，就不是规则，是愿望。**
> 对应 fitness function 文献的 the one rule。现有 `AGENTS.md` 七条规则中，只有「DSN 不硬编码」「TODO 清零」等少数有机械核对，P1–P10 里大部分没有。

### 机制 A｜三态分离（解决 G1）

不重写设计正文，只加一层状态映射：

| 态 | 真相源 | 载体 | 变更方式 |
|---|---|---|---|
| as-designed | 设计文档 + DEC/ADR | `docs/design/` | 只增不改；推翻用 supersede |
| as-built | 代码 + 状态栏 | 每份模块文档加 5 行状态表（`已实现/部分/未实现/有意延迟` + 证据） | 每次代码变更后更新状态行（AI 可做，人审） |
| as-tested | 测试 + gate 证据 | `internal/*/*_test.go`、两个 smoke、gate 状态表 | CI 自动生成判定 |

**关键**：三者不互相复制内容，只互相引用。设计正文写「应该是什么」，状态栏写「现在到哪了」，测试写「证据在哪」。

### 机制 B｜偏差单 DDR（解决 G2/G3/G11 与所有阶段差）

新建 `docs/design/deviations/` 目录，一条偏差一个文件，格式固定（Nygard 五要素变体）：

```
DDR-001: WORM 库外锚定未实现
状态: open            # open → accepted(带理由) → waived(带批准人/有效期) → closed(补实现后)
偏离的设计: design.md B6 第③层 / plan.md gate #6 / m1-ledger.md §3
实际: 仅应用角色权限 + 哈希链；AnchorChain 无实现
影响: gate #6 按字面未过；高权限全链篡改无库外对照
处置: 待用户拍板补实现 or 显式暂缓（风险接受人 / 复核日期）
证据: grep AnchorChain = 0；TestTamperDetected_ByHashChain
```

**为什么不直接改设计正文**：改了正文就抹掉了「当初为什么这样设计」和「何时开始偏离」——这正是 ADR 只增不改要防的。配置管理实践也明确：**授权一个偏差 ≠ 修改基线**。

### 机制 C｜Gate 证据化（解决 G2/G3/G4 + G1 的 gate 部分）

把 7 条硬 gate 变成有名字、有命令、有判定的 fitness function：

| Gate | Fitness function（可执行判定） | 当前状态 |
|---|---|---|
| #1 读取者/行动者隔离 | `TestDispatchShadow_NoRealSend_NoFreeText` + 进程权限分离检查 | 单测绿；渗透测试未做 |
| #2 写操作可审计 + MCP→L3 | `TestWriteTools_Disabled` + `TestClassifyLevel_MCPContaminated` | 绿（写工具关闭符合 v0） |
| #3 影子模式先行 | smoke 中 `shadow=true` + 真实发送路径不存在 | 绿 |
| #4 不接个人邮箱 | 配置扫描：无 mail connector 接入个人域 | 绿（无邮件 connector） |
| #5 数据不出域 + ACL 传播 | `TestQuery_ScopeEnforcedWithAudit` + CORS 白名单断言 | 部分（per-user 身份见下） |
| #6 WORM 纵深 | `TestTamperDetected_ByHashChain` + **锚定存在性检查（当前会红）** | **未过** |
| #7 MCP per-user 凭据 | **IdP 归因检查（当前会红：只有 `-user` flag）** | **未过** |

**时间尺度分层**（跨领域的关键区分）：硬 gate = constraint，每次提交跑；召回/精度、可行动率、10 分钟 PM 任务 = fitness function，周期性跑且看趋势。当前项目把两者都写成文档里的 checkbox，所以「跑过一次就算过」。

### 补充｜待输入进入假设账本（解决 G5）

待输入 #6/#7/#8 从静态表格改为带状态的条目：每个写「当前状态 / 阻塞哪条 gate / 未取回时的降级判定 / 取回动作 / 责任人」。未取回时相关 gate 标 **BLOCKED**，不是 PASS 也不是 SKIP。

---

## 5. 自洽性论证：为什么这套解法和平台自己的设计同构

这不是从外部硬套的流程，而是把平台已有的 P4 闭环用在自己的文档治理上：

| 平台概念（design.md C3/D2） | 文档治理中的对应物 |
|---|---|
| 期望状态规则 | 「设计文档应与实现一致」「每条硬 gate 有可执行证据」 |
| 偏差对象 | DDR 偏差单（有状态、有 owner、水平触发） |
| 水平触发 | 每次代码变更为输入跑一次设计一致性检查，偏差未关单就持续在册 |
| stale 冻结 | 待输入 #6/#7/#8 未取回时，相关 gate 标 BLOCKED 而非伪造判定 |
| 可行动率 | 偏差单中被「补实现或显式豁免」处置的比例，而不是偏差总数 |

**结论**：最优解不需要发明新概念，只需要把平台自己的核心机制向内应用一次。这也是对 DESIGN 原则 P4 的一次实证——「闭环不是发一次通知」，同理「审计不是写一份报告」。

---

## 6. 双向钢人论证（防我只给自己找支持理由）

### 裁决一：建三机制 vs 直接补 16 处文档

- **正方**：补机制一劳永逸；下次代码演进时状态自动暴露。且收敛后真问题只有 4 项，补 16 处文档会把 6 项阶段差写成「缺陷修复」，制造假历史。
- **反方（最强）**：孵化期只有 1–2 人，ADR + fitness function + 配置管理三态听起来是重型流程；DEC-7 的核心就是别让流程拖慢迭代。若这套机制本身成为负担，就是新的历史包袱。
- **裁决**：取**最小版**——一个状态表（7×5 行）+ 一个偏差目录（4 个文件）+ 一个 gate 核对脚本（7 行 grep/测试判定），**不引入外部工具、不改 CI 配置**。总维护成本 < 30 行/次变更。
- **推翻条件**：若两周内状态表更新超过 3 次仍没人（含 AI）主动维护，说明 pull 型问题没解决，需要升级为 merge-time 强制检查。

### 裁决二：偏差单 vs 直接改设计正文

- **正方（改正文）**：最直接，文档立刻「正确」，接手者不会被误导。
- **反方（最强）**：改正文抹掉决策历史与偏离时点；ADR 十五年实践一遍遍证明「accepted 不编辑」；配置管理里「waiver 不修改基线」是硬纪律。改完正文后，下次有人问「当时为什么这么定」，答案就永久消失了。
- **裁决**：正文保留；加偏差单 + 状态栏。README/文档索引指向偏差目录，保证接手者能看到当前态。
- **推翻条件**：若用户明确表示「孵化期不需要保留设计原貌，只要当前态正确」，则改为直接改正文，但需在 DEC 里记一条「设计文档可覆盖」的反向决策。

### 裁决三：16 项全修 vs 只修 4 项

- **正方（全修）**：清单已产出，逐条做最省心，不留遗漏。
- **反方（最强）**：把阶段差当缺陷修，会诱导实现去「补齐」本不该在 v0 存在的功能（如 triage 中间态、渲染缓存、SPI 四问），直接违反 DEC-7「孵化期快速迭代」与 P1「必填只减不增」的精神。
- **裁决**：按 §1 收敛，6 项阶段差降级为「设计演进未登记」，只记偏差单不补实现。
- **推翻条件**：若待输入 #6 取回后发现真实试点项目确实需要显式 triage（例如 PM 处置冲突频繁），则 G9 升级为真缺口并排期。

---

## 7. 最小闭环（第一个可独立验收的动作）

按 skill 的「先跑通一个最小可验收闭环」原则，选 G2 做样板：

1. 建 `docs/design/deviations/DDR-001-worm-anchor.md`，状态 `open`。
2. 加一个只读核对脚本（或 Makefile target）`verify-gates`，对 7 条硬 gate 各跑一条判定命令；当前预期输出 3 PASS / 2 FAIL（#6、#7）/ 2 部分（#1 渗透未做、#5 per-user 身份）。
3. 在 m1-ledger.md / m6-mcp.md 各加 5 行状态栏，指向 DDR-001 / DDR-002 与 gate 证据。
4. **验收**：`make verify-gates` 能稳定复现 2 条红；README 的 gate 状态表与脚本输出一致；接手者从 README 出发 5 分钟内能看到「哪条 gate 没过、为什么、谁要拍板」。
5. 跑通后再复制到 G3/G4，最后处理 6 项阶段差登记。

**注意**：这一步只动文档与只读核对脚本，**不碰 CI 配置、不改业务代码**（授权边界内）。

---

## 8. B 类待拍板（不自行假设）

| # | 问题 | 默认建议 | 阻塞什么 |
|---|---|---|---|
| 1 | G2：补库外锚定实现，还是显式暂缓并接受风险？ | 显式暂缓（孵化期），但必须改正 README 的「双层」误述 | gate #6 判定、DDR-001 状态 |
| 2 | G3：生产 MCP 的 per-user 凭据走哪条路径（IdP / token 传递 / 仅内网）？ | 明确 dev=flag（禁止个人层数据）、prod=IdP，先写设计不急于实现 | gate #7 判定、DDR-002 状态 |
| 3 | G4：个人层访问日志本期补最小实现，还是登记风险接受？ | 登记风险接受 + 明确接受人，避免红线配套长期悬空 | design.md C6 ⑤ 状态 |
| 4 | G5：三个待输入是否启动取回？谁负责？ | 先给 #6/#7/#8 加 BLOCKED 降级口径，取回动作待你指派 | M0a/M1 相关 gate 能否判定 |

**裁决结果（2026-12-06 用户拍板）**：
1. G2 → **补实现**：`internal/ledger/anchor.go` 库外只追加锚点（文件哈希链 + 0444 + O_EXCL）；`cmd/anchorctl` 写入/校验；gate #6 判定从 FAIL 改为 PASS（本地目录形态，生产 Object Lock 待部署决策）。
2. G3 → **补实现（非 IdP，采用平台凭证 token）**：新增 `authd` 与 `internal/auth`，DB 只存 `sha256(token)`；每 MCP 实例用自己 `.env` 凭证向平台 whoami 登录；浏览器只送 Bearer，网关 strip 并注入可信身份。gate #7 判定 PASS；`.env.example` 入库、`.env` 被 ignore。
3. G4 → **补实现**：`personal_access_log` + 审计链同步写入，语义层 `Query` 唯一出口挂审计；被访问人本人可查、他人 403。design.md C6 ⑤ 状态从「缺机制」改为已实现。
4. G5（待输入 #6/#7/#8 取回）本轮未裁决，保持 BLOCKED 口径，不自行假设。

**D 类默认假设**（不阻塞，供事后确认）：把 6 项阶段差视为有意迭代安排；把 stdio 内网 agent 视为 #8 确认前的合法形态；把 fixture 数据视为机制验证而非指标验收；新增 D-T1..D-T5 见 `probes/exploration-triad.md` §4。

---

## 9. 自查、来源与复核

**自查发现**：本报告初稿沿用二手说法写「6 条硬 gate」，复核 `plan.md` 真源后确认是 **7 条**，已全部修正。这正是本报告 §2 批评的错误——用别人的结论当真源。记录在此以示警：机械核对必须回到产生该事实的那份文件。

跨领域来源（检索于 2026-12-06）：
- ThoughtWorks, *Fitness function-driven development*；Ford / Parsons / Kua, *Building Evolutionary Architectures*（2017）— 「constraint vs fitness function」与 the one rule。
- EN 9223-102:2018 配置状态核算（as-designed / as-built / in-use）；NASA acceptance-data guidance 与 ECSS-M-ST-40C Rev.1（as-built vs as-designed 系统比对）；archelps.com *How do we reconcile as-designed, as-built and as-tested?* — 「证据只对它所代表的配置有意义」。
- Michael Nygard（2011）ADR 格式；adr.github.io 模板集；getlockstep.dev *Architecture Decision Records: a practical guide*（2026）— ADR 的 pull-not-push 通病与 merge-time gate。

复核命令：

```bash
grep -rn '^func Test' internal/*/*_test.go | wc -l      # 证据总量
grep -rn 'AnchorChain\|LogPersonalAccess' internal cmd  # 两条硬 gate 的空白证据
grep -n 'user :=\|role :=' cmd/mcpd/main.go            # G3 的实现真源
sed -n '1,30p' AGENTS.md                                # 元规则的落点
```
