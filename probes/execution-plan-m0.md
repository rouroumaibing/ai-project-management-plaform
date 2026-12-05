# Phase 2 执行方案 — 全模块开发（M2–M7 + M0a 前端）

> 依据：`probes/exploration-m0.md`（唯一事实来源）+ `docs/design/modules/m2–m7`（契约）+ plan.md（gate）。
> 定档：前后端均实现 / 每模块首闭环 / 每模块独立服务 / 端到端数据流判据。

## 0. 完成判据（Phase 0 定死，不可放宽）

1. 各模块契约单测/集成测试全绿（`make verify`）
2. **端到端数据流冒烟通过**：fixture → connectord 写账本（含 provenance 冲突）→ semanticd 查询（裁剪生效）→ signald 检出 contradiction → actiond 影子触达 → dashboardd 渲染页面含信号与盲区 → mcpd 工具与语义层同参结果一致（三方一致）
3. 九对账逐项对账完成
4. 安全硬 gate 子集（首闭环范围内）：越权查询=空结果+审计；默认拒绝 ACL；触达 schema 无自由文本字段（编译期成立）；影子模式零真实发送；MCP 写工具注册位存在但关闭

## 1. 服务与代码结构

```
internal/ledger/         # M1 已有 + 002 迁移扩展（provenance/origin/ext 列）+ AppendProvenance/QueryEntities
internal/connector/      # M2：SPI + fixture 插件 + 健康状态机 + ACL 默认拒绝 + 身份映射 + 盲区
internal/semantic/       # M3：QuerySpec 编译 + 编译期裁剪谓词 + 指标注册表 + 审计
internal/signal/         # M4：三类规则纯函数 + signal 状态机 + triage
internal/action/         # M5：期望状态规则 + 偏差状态机 + 影子触达 + 审批分层
internal/mcpserver/      # M6：工具集薄封装 semantic + untrusted/freshness 标注 + 白名单
internal/spec/           # M7：Spec YAML 解析校验 + 渲染 + 部分降级
cmd/connectord|semanticd|signald|actiond|mcpd|dashboardd   # 独立服务进程
web/                     # M0a 前端：工作台 + 风险与信号（静态，dashboardd 托管）
fixtures/project-alpha/  # 模拟数据：两来源（tracker/sheet）+ 冲突 target_date + 身份别名
specs/                   # 示例 Spec YAML（迭代风险总览）
scripts/smoke.sh         # 端到端冒烟脚本
```

## 2. 用例拆解（模块级，断言期望值来源 = 模块契约 §6 或探针实测）

### M2 connector（E-C1..C6）
| # | 用例 | 操作 | 断言（来源） |
|---|---|---|---|
| C1 | fixture 同步 | SyncNow(tracker) + SyncNow(sheet) | 实体落账本；provenance 各带 source+as-of；返回 SyncSummary 条数正确（契约 §5） |
| C2 | ACL 默认拒绝 | fixture 一条记录 scope 无法映射 | 该记录不入账本 + 审计出现拒绝记录（契约 §2 ③） |
| C3 | 身份映射 | alias 张三→u-zhangsan confirmed；别名冲突条目 | owner 归一；冲突 state=conflict 保留不裁决（契约 §2 ④） |
| C4 | 健康状态机 | 注入连续失败/超时 | normal→disconnected 迁移 + 报警记录；恢复→normal（契约 §3 状态机） |
| C5 | 盲区 | last_sync 超阈值 | ListBlindSpots 命中；恢复后消除（契约 §2 ⑦） |
| C6 | 漂移检测 | 改 fixture schema | DetectSchemaDrift 命中字段变更（契约 §5，gate M0b） |

### M3 semantic（E-S1..S4）
| # | 用例 | 操作 | 断言 |
|---|---|---|---|
| S1 | 编译期裁剪 | PM 查询有 scope 项目 / 公司级查询 | 有权返回行；越权=**空结果+审计**（契约 §3） |
| S2 | 层级遮蔽 | 公司级查询带个人明细维度 | 个人层字段遮蔽（C6 矩阵） |
| S3 | 指标注册表 | RegisterMetric(risks_open_s0s1)+Aggregate | 注册后可聚合；未注册指标明确报错（契约 §5） |
| S4 | 口径回归 | 改错 metric 表达式再注册 | 回归测试拦截（契约 §3 取舍 2） |

### M4 signal（E-G1..G4）
| # | 用例 | 操作 | 断言 |
|---|---|---|---|
| G1 | contradiction 检出 | 两来源同字段不同值 + Scan | signal 落账本 trust=confirmed、evidence 含两来源值+as-of、subject_refs[0]=实体（契约 §2/取舍1） |
| G2 | triage 认可 | ConfirmSignal | 生成 risk（走 M1 状态机）双向挂链 confirmed_as；重复确认幂等（契约 §5） |
| G3 | 驳回必附理由 | DismissSignal 无理由 / other 无文本 | 两次均拒绝；带词表理由成功（契约 §3 状态机） |
| G4 | staleness/process_fact | 盲区 / target_date 改 ≥2 次 | staleness 随盲区生成与消除；process_fact 事实链检出（契约 §2） |

### M5 action（E-A1..A4）
| # | 用例 | 操作 | 断言 |
|---|---|---|---|
| A1 | 规则评估→偏差 | S0 风险无 mitigation，EvaluateRules | deviation(open) 建立且去重（契约 §2 ②） |
| A2 | 影子触达 | Dispatch（影子开关开） | 影子记录含收件人/投影/层级；**零真实发送**（契约 取舍4） |
| A3 | 层级判定 | L1 内部提醒 / MCP 来源写操作 | L1 自动；MCP 来源→L3+Contaminated=true 且无降级参数（契约 §2 ③） |
| A4 | 偏差状态机 | acknowledge→snooze→resolve / 非法迁移 | 合法迁移成功；非法拒绝；resolved 不复活（契约 §3） |

### M6 mcp（E-M1..M3）
| # | 用例 | 操作 | 断言 |
|---|---|---|---|
| M1 | 工具回环 | InMemoryTransport 调 aggregate_metric | 与 semanticd 同参结果一致（三方一致 gate，契约 §6） |
| M2 | untrusted/freshness 标注 | get_entity 返回 | 字段级 untrusted map（title/value 类=true）+ freshness 标记（契约 §2 ⑤） |
| M3 | 写工具关闭 | 尝试注册/调用写工具 | 注册位存在但特性开关关闭（契约 取舍2） |

### M7 spec + 前端（E-D1..D3）
| # | 用例 | 操作 | 断言 |
|---|---|---|---|
| D1 | Spec 校验/渲染 | 迭代风险总览 spec | ValidateSpec 过；Render 出 HTML；引用未注册指标→组件错误卡而非整页失败（契约 §6 部分降级） |
| D2 | 权限切片 | 公司级 vs PM 渲染同一 Spec | 两角色组件内容差异（C6 切片在语义层） |
| D3 | 前端两页 | 打开工作台/风险与信号 | 盲区横幅、KPI、信号清单（evidence 两来源值并陈+as-of）从 API 真实取数 |

### 端到端冒烟（E-E1）
fixture → connectord -once → signald scan → semanticd 断言（裁剪/指标）→ actiond evaluate+dispatch（影子）→ dashboardd 页面含信号与盲区 → mcpd 工具一致 → 全链路审计与盲区可观测。

## 3. 运行前提清单

1. `make db-up`（PG 18.7 @5433）
2. Go 1.27 + MCP SDK v1.9.0（go.mod 已含）
3. 测试 DSN 经 `LEDGER_DSN`/`LEDGER_APP_DSN` 注入（已有纪律，Makefile 承接）

## 4. 待确认项

无（B 类四项已在 Phase 0 答复）。

## 4b. 已采用的默认假设（D 类，交付后请人确认）

| # | 假设 | 依据 |
|---|---|---|
| D1 | v0 身份供给=header/flag 显式注入（OAuth per-user 归 v1） | DEC-6 #8 未确认前不对云侧开放；探索 §4 |
| D2 | M5 偏差/触达落 actiond 自有表（action_* 前缀），不入账本实体 | 契约「v0 不实体化」的本意是不进 M1 实体模型；e2e 可观测需要持久面 |
| D3 | severity/due_date/mitigation 走 ext JSONB | m1 契约 B1 扩展字段吸收变更；GIN 可查 |
| D4 | MCP v0 走 stdio；测试用 InMemoryTransports | 探针 P3 实证 |
| D5 | 前端演示用身份切换器（dev 便利） | M0a 只读，无写路径风险；生产需替换真实身份源 |
| D6 | YAML 解析用 gopkg.in/yaml.v3 | go get 可得；仅 M7 用 |
| D7 | 服务间调用 = HTTP JSON（semanticd 为主出口），端口 8081–8086 | 独立服务形态的最简互联；MCP 出口白名单核对对象即 semanticd 地址 |

## 5. 分期表

| 期 | 内容 | 验收 |
|---|---|---|
| 期1 | 002 迁移 + ledger 扩展 API + fixture | 现有账本测试回归绿 + 新 API 单测绿 |
| 期2 | M2 connector（SPI+状态机+ACL+身份+盲区+漂移） | E-C1..C6 |
| 期3 | M3 semantic（裁剪+注册表+审计） | E-S1..S4 |
| 期4 | M4 signal（规则+状态机+triage） | E-G1..G4 |
| 期5 | M5 action（偏差+影子+审批分层） | E-A1..A4 |
| 期6 | M6 mcp + M7 spec + 前端 + 冒烟脚本 | E-M1..M3 / E-D1..D3 / E-E1 |
| 期7 | 九对账 + 抽样回归 + 上下文沉淀 + 提交 | §0 判据 |
