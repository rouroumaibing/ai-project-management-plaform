# AI 原生项目管理平台（孵化期）

多来源项目事实的**记录 / 呈现 / 同步**平台：把 tracker、表格、邮件等来源的事实收敛到追加写账本，
经唯一语义出口按可见性裁剪后呈现，并对矛盾 / 陈旧 / 过程事实生成信号。
**平台零内嵌 LLM**（DEC-6）；AI 作为外部 agent 经 MCP 消费数据。

## 快速上手

```bash
make db-up          # PostgreSQL 18 @127.0.0.1:5433（docker compose）
make verify         # go build + go vet + go test（需 LEDGER_DSN/LEDGER_APP_DSN，见 Makefile）
make smoke          # 七服务 + anchorctl 真实进程端到端冒烟
make fe-install && make fe-verify && make smoke-fe   # 前端安装/类型检查+构建/分离链路冒烟
make mcp-install && make mcp-verify && make smoke-mcp   # MCP 依赖/契约测试/真实链路冒烟
make verify-gates       # 7 条硬 gate 只读判定（PASS/PARTIAL/BLOCKED 如实输出）
cd frontend && npm run dev                            # http://127.0.0.1:5173，输入 dev token 登录
```

长命令一律后台运行 + 日志落盘（前台 `make smoke` 曾两次 300s 超时，后台实际 2–3s 完成）。

**认证**：平台经 `authd` 校验个人 token（DB 只存 SHA-256），浏览器只送 `Authorization: Bearer`；
网关 strip 伪造头后注入可信身份。MCP 每个实例用自己 `mcp/aipmp/.env` 的凭证登录（模板 `.env.example`
入库，`.env` 被 ignore）；dev token 见 `fixtures/auth-users.json`，**禁止用于生产**。
`cmd/anchorctl -anchor / -verify` 维护库外审计锚点（本地目录，生产应替换对象存储保留锁）。

**MCP 独立目录**：`mcp/aipmp/` 是 Python FastMCP 工程（`server.py` + `pyproject.toml`/`uv.lock` + `.env.example`）。
从仓库根 `make mcp-install` 装依赖；`uv run --project mcp/aipmp python mcp/aipmp/server.py` 以 stdio 启动；
`make smoke-mcp` 验证工具与语义层同参一致。工具只经 dashboardd 网关取数，Go 侧不再持有第二份 MCP 实现。

## M 编号 ↔ 代码 ↔ 设计文档

M 编号是**设计里程碑**，不是目录名；实现按依赖顺序 M1→M7，迭代节奏见 `docs/design/plan.md`（DEC-7）。
每份模块文档 §9 是 as-built 状态栏，§7 只是设计自洽检查（非实现验收）。

| 里程碑 | 设计文档 | 代码位置 | 服务 |
|---|---|---|---|
| M0a/M1 账本与存储 | `docs/design/modules/m1-ledger.md` | `internal/ledger/`（含 migrations、config、锚定） | `cmd/anchorctl`（运维 CLI） |
| M0b/M2 Connector 与身份映射 | `m2-connector.md` | `internal/connector/` | `cmd/connectord` :8081 |
| M3 语义层（唯一出口） | `m3-semantic-layer.md` | `internal/semantic/` | `cmd/semanticd` :8082 |
| M4 信号引擎 | `m4-signal-engine.md` | `internal/signal/` | `cmd/signald` :8083 |
| M5 动作层（Loop Controller） | `m5-action-layer.md` | `internal/action/` | `cmd/actiond` :8084 |
| M6 MCP 服务 | `m6-mcp.md` | `mcp/aipmp/`（Python FastMCP）+ `internal/auth/` | `mcp/aipmp/server.py`（stdio）、`cmd/authd` :8087 |
| M7 Spec 看板 | `m7-spec-dashboard.md` | `internal/spec/` + `frontend/` | `cmd/dashboardd` :8086（纯 API 网关） |

前端 `frontend/`（Vite + Vue3 + TS）独立部署；契约见 `docs/api.md`，SSR `/render` 保留在服务端。

## 术语速查（完整定义见 `docs/design/modules/README.md`）

| 术语 | 一句话 |
|---|---|
| 信封 / 实体 | 所有实体共有的字段集；核心五实体 = requirement/task/risk/issue/initiative（+ signal） |
| trust / status | 信封字段：来源可信度 / 业务状态；signal 的 status 与偏差 **state** 不是同一个状态机 |
| 盲区 | 来源数据超新鲜度阈值：只标记残缺事实，不造风险、不触达 |
| 偏差对象 | 期望状态规则被违反后产生，有独立生命周期（open→…→resolved/stale） |
| 触达 | Loop Controller 的动作统一叫法；「报警」只指 connector 运维健康报警 |
| 可行动率 | 需要人调查/缓解/升级/决策的触达占比（收到不算处置） |
| 展示值 / 原值 | 多来源冲突时选展示值，各来源原值 + as-of 永久保留，不静默裁决 |

## 文档与证据索引

- 愿景 / 设计 / 规划：`docs/design/vision.md`、`design.md`、`plan.md`（v0.5，三轮评审后基线）
- UI：`docs/design/ui/`（PRD/DRD + 历史原型 HTML——**设计交付物，运行实现以 `frontend/` 为准**）
- API 契约：`docs/api.md`；自动化环境与踩坑：`docs/automation-context.md`
- 代码库复盘：`docs/review-2026-12-05.md`（架构包袱 / 接手成本 / 卡顿 / 返工根因）
- 设计缺口与根因：`docs/design/gap-analysis-2026-12-06.md`、`root-cause-cross-domain-analysis.md`
- 偏差单（as-designed ↔ as-built）：`docs/design/deviations/`；硬 gate 证据表：`docs/design/plan.md`「硬 gate 状态表」
- `probes/` = 探索记录与证据脚本，**不参与构建**（WORM 探针、MCP 探针、各阶段执行方案）

## 安全硬约束（不得为图方便关闭）

- 语义层是唯一数据出口；PM 查询按项目白名单裁剪，白名单为空 = 零可见；身份来自平台 token，前端不得伪造
- 账本追加写三层：应用角色无 DDL + 审计行哈希链 + 库外只追加锚点；审计事件不可改删
- 个人任务明细访问写日志且被访问人可查；共享凭据一律禁止（MCP 每实例一凭证）
- `WRITE_TOOLS_ENABLED=false`（MCP `.env`）、shadow 模式：MCP 写操作与真实触达的硬 gate
- 数据不出域：平台零内嵌 LLM；外部 agent 仅经 MCP，出口合规确认前不开放
