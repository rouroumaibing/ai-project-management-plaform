# 模块设计文档索引

> 依据 vision.md / design.md / plan.md（v0.5，2026-12-05）拆分。模块边界按「独立演进、边界清晰、对应实现单元」划分；
> 跨切面不单独成模块：权限裁剪归 M3 语义层、审计归 M1 账本、身份映射归 M2 connector。
> 视觉与界面设计见 `../ui/`（PRD/DRD），不在本目录范围。

## 模块清单与依赖顺序

```
M1 账本与存储 ──→ M2 Connector 与身份映射 ──→ M3 语义层（唯一出口）
                                                  │
                    ┌─────────────────────────────┼──────────────┐
                    ↓                             ↓              ↓
            M4 信号引擎                    M7 Spec 看板      M6 MCP 服务
                    ↓
            M5 动作层（Loop Controller）
```

实现顺序即依赖顺序（对应 plan.md M0a→M3）：M1 → M2 → M3 先行（M0a/M0b），
M4/M7/M6 随后（M1/M2 迭代），M5 最后（M3 迭代，真实触达前必须影子模式）。
各文档 §7 是设计自洽检查（非实现验收），§9 是实现状态栏（as-built）；设计偏离登记在 `../deviations/`。

| 文档 | 模块 | 对应迭代 | 复杂度 |
|---|---|---|---|
| `m1-ledger.md` | M1 账本与存储 | M0a | 复杂 |
| `m2-connector.md` | M2 Connector 与身份映射 | M0a/M0b | 复杂 |
| `m3-semantic-layer.md` | M3 语义层 | M0a/M1 | 中等 |
| `m4-signal-engine.md` | M4 信号引擎 | M2 | 中等 |
| `m5-action-layer.md` | M5 动作层（Loop Controller） | M3 | 复杂 |
| `m6-mcp.md` | M6 MCP 服务 | M1 | 中等 |
| `m7-spec-dashboard.md` | M7 Spec 看板 | M1 | 中等 |

## 跨模块概念空间（全局术语，各模块文档直接引用，不得另造同义词）

| 概念 | 定义 | 首次出现 |
|---|---|---|
| **信封（Envelope）** | 所有实体共有的通用字段集：id / entity_type / title / status / trust / owner / roles[] / scope / source_system / source_ref / origin / field_provenance / ext | design.md B2 |
| **实体（Entity）** | 核心五实体：requirement / task / risk / issue / initiative | design.md B3 |
| **信号（Signal）** | 风险的第一来源：contradiction / staleness / process_fact / extracted（四类），有独立生命周期 | design.md B3.6 |
| **盲区（Blind Spot）** | connector 数据超新鲜度阈值产生的记录——只标记残缺事实，不产生风险、不触发触达 | design.md C4 |
| **偏差对象（Deviation）** | 闭环的原子：期望状态规则被违反后产生，有 open/acknowledged/snoozed/resolved/stale 生命周期 | design.md C3 |
| **期望状态规则（Desired-State Rule）** | PM/平台声明的「应该是什么」（如 S0 风险 48h 内必须有 mitigation），违反即产生偏差对象 | design.md C3 |
| **触达（Touchpoint）** | Loop Controller 发出的提醒/升级动作；统一叫法，不用「告警/预警/提醒」混称 | design.md C5 |
| **报警（Health Alarm）** | **仅指 connector 健康报警**（失联/漂移，运维向，红线 #3）；与「触达」是两个概念——触达面向项目角色，报警面向平台运维，两者通道与度量均独立 | design.md A2 / 红线 #3 |
| **来源（Source）** | 被接入的外部系统（tracker / sheet / mail…），由 connector 接入 | vision §四 |
| **展示值 / 原值** | 同一字段多来源值并陈时：按来源优先级选择的显示值为展示值；各来源值 + as-of 永久保留为原值，永不覆盖 | design.md B5b |
| **scope** | 实体归属（项目 + 用户组），由 connector 从源系统 ACL 映射；语义层查询时强制裁剪；无法映射默认拒绝 | design.md B1.7 |
| **处置分类** | D1 词表：已处理/已升级/仅供参考/已知在册/重复/数据陈旧/非风险/不是我的；仅「收到」不算有效处置 | design.md D1 |
| **可行动率** | 需要人做出调查/缓解/升级/决策的触达占比（分母含未处置） | design.md D2 |

## 全局不变量（各模块设计不得违反）

1. 语义层是唯一数据出口（P3）——除账本写入路径外，任何消费方不得绕过
2. 账本只追加：原值 + as-of 永久保留，冲突不静默裁决（P2）
3. 数据不出域：平台零内嵌 LLM（DEC-6）；MCP 出口合规确认（待输入 #8）通过前不对云侧 agent 开放
4. 读取者/行动者隔离（P8）：能读原文的组件无发送能力；通知只含证据的结构化投影
5. 所有写操作 100% 可审计；经 MCP 的写操作默认受污染 → L3（P7）
6. 必填字段只减不增（P1）；不造默认值——缺失宁可盲区不可编造
