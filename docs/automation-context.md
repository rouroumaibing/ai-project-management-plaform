# 自动化上下文（AI 接手前必读）

> 由真实失败过程沉淀（automation-task-execution Phase 5）。条目格式：类别/现象/归因/解法/类型/日期。

## 环境启动

1. `open -a Docker`（daemon 就绪约 20–200s，用 `docker info` 探测）
2. `make db-up`（= `docker compose up -d` + pg_isready 等待）→ PostgreSQL 18.7 @ `127.0.0.1:5433`（db=ledger，容器名 ledger-db）
3. 测试：`make test` / `make verify`（DSN 由 Makefile 注入 `LEDGER_DSN` / `LEDGER_APP_DSN`；Go 代码零 DSN 字面量，跨环境直接 export 两个变量覆盖）
4. 全模块服务（M2–M7）：`make smoke`（真实进程端到端：connectord:18081 → semanticd:18082 → signald:18083 → actiond:18084 → dashboardd:18086，mcpd 为 stdio）
5. 手动起服务：`go build ./...` 后逐个跑 `cmd/<service>`；前端为独立工程 `frontend/`（Vite+Vue3+TS）：
   - dev：`make fe-install` 后 `cd frontend && npm run dev` → http://localhost:5173（Vite proxy 同源转发 /api /connect /render 到 dashboardd:8086）
   - dashboardd 已纯 API 网关化：不再托管静态文件（`/` 返回 404），探活用 `/healthz`
   - 契约见 `docs/api.md`

## 常用命令

| 命令 | 用途 |
|---|---|
| `make verify` | 质量门三件套（build + vet + test 8 包含进程内 e2e，DSN 自动注入） |
| `make smoke` | 真实进程端到端冒烟（5 服务 + 全链路断言，幂等可重跑） |
| `docker exec ledger-db psql -U postgres -d ledger -Atc "select * from verify_audit_chain();"` | 手工校验审计哈希链 |
| 写死值核对 | internal/ 业务代码应零命中；compose/flag/smoke 的 infra 缺省属正确归属。随 automation-task-execution skill 分发的 `check_hardcoded_values.py` 不在本仓库，仓库内无此脚本，改人工核对（`grep -rn 'postgres://\|127.0.0.1' internal/` 应为零命中） |

## 踩坑条目

| 类别 | 现象 | 归因 | 解法 | 类型 | 日期 |
|---|---|---|---|---|---|
| 环境 | PG 18 容器启动即崩（`is not running`） | 镜像 18+ 改挂载约定：须挂 `/var/lib/postgresql`（非 `.../data`），见 docker-library/postgres PR 1259 | compose 卷路径已改；升级镜像时注意 | 根因修复 | 2026-12-05 |
| 工具 | `psql -c "多语句"` 中途报错 → 前面已成功的建表/插入**整体回滚** | `-c` 多语句 = 单事务 | 探针/调试时逐条执行或显式控制事务 | 根因修复 | 2026-12-05 |
| 库 | pgx v5 `Conn.Conn()` 返回 `*pgx.Conn`（扩展协议），其 `Exec` **不支持多语句** | 扩展协议限制 | 迁移执行走 `conn.Conn().PgConn().Exec()`（简单协议 MultiResultReader） | 根因修复 | 2026-12-05 |
| 库 | GIN 索引在 <几千行/低选择性查询下 EXPLAIN 显示 Seq Scan | 规划器阈值行为，索引本身可用（`enable_seqscan=off` 验证走 Bitmap Index Scan） | 验收断言勿依赖「必须走索引」，用功能断言 | 根因修复 | 2026-12-05 |
| 安全 | 超级用户可 `ALTER TABLE ... DISABLE TRIGGER` 绕过 WORM 触发器 | PG 权限模型事实（探针 P3b 实证） | 双层 WORM（触发器+权限）+ 哈希链检出兜底；库外锚定为 v1 项 | 根因修复 | 2026-12-05 |
| 并发 | 审计链 `prev_hash` 取链尾存在并发断链风险 | 先读后写竞态 | 事务级 `pg_advisory_xact_lock(721)` 串行化；吞吐瓶颈时再议队列化 | 根因修复（已知取舍） | 2026-12-05 |
| 探针 | 探针脚本重复执行会重复插入（非幂等） | 探针 DDL 用 IF NOT EXISTS 但 INSERT 无守卫 | 正式迁移已接管；探针表由迁移清理 | 临时 workaround | 2026-12-05 |
| 并发 | 多服务进程/多测试包同时启动迁移 → `tuple concurrently updated` 后升级为 `deadlock detected` | 并发 DDL（no-op DDL 也取 ACCESS EXCLUSIVE）与业务事务锁成环 | 迁移版本表 `schema_migrations` + advisory lock(722)：已应用走快路径零 DDL | 根因修复 | 2026-12-05 |
| 库 | MCP SDK v1.9 `Server.Run` 是阻塞调用 | 同步运行循环 | 放 goroutine（InMemoryTransports 测试回环模式，见 mcp/aipmp/mcpserver/mcpserver_test.go） | 根因修复 | 2026-12-05 |
| 库 | stdio 传输构造是 `&mcp.StdioTransport{}`（零值结构体），没有 NewStdioTransport | SDK API 面（源码确认） | 直接字面量 | 根因修复 | 2026-12-05 |
| 设计 | `FixtureSource.DisplayName()` 从文件内容实时解析，文件损坏后健康键漂移成路径 | 健康键依赖了可变数据 | source_system 构造期解析一次固定 | 根因修复 | 2026-12-05 |
| 设计 | 结构体无 json tag → API 导出 Go 大写字段名，前端/断言键名混乱 | 缺 API 契约 | `EntityRow` 加小写 snake_case tag；前端同步 | 根因修复 | 2026-12-05 |
| 幂等 | 信号 Scan 重跑返回 0（幂等键撞上轮数据） | 「返回新建数」语义在重跑场景语义崩坏 | 改为「返回检测到的信号 id（新建或既有）」 | 根因修复 | 2026-12-05 |
| 工具 | pnpm install 稳定报 `[ERR_PNPM_EIO] [symlinkAllModules] No such file or directory`（清理 node_modules、hoisted linker 均复现）；npm install 同工程一次通过 | pnpm 链接阶段与本机执行环境不兼容（具体系统调用未定位） | 前端统一用 npm（package-lock.json 提交）；Makefile fe-install 用 npm | 临时 workaround | 2026-12-05 |
| 环境 | Node 22 下 `vite --port 5173` 缺省只监听 `[::1]`（IPv6），`curl http://127.0.0.1:5173` 不通（000），`http://localhost:5173` 通 | vite server.host 缺省 localhost，Node 解析为 IPv6 | vite.config.ts 显式 `server.host: '127.0.0.1'`；脚本探活统一用 127.0.0.1 | 根因修复 | 2026-12-05 |
| 库 | `PgConn().Exec(...).Close()` 只返回 `error`，不是 `(result, error)`，按后者写会编译失败 | pgx v5 MultiResultReader API 面 | `if err := ...Exec(ctx, sql).Close(); err != nil`；编译前先对照已有调用点 | 根因修复 | 2026-12-05 |
| 环境 | 新会话里 `make db-up` 报 docker socket 不存在 | Docker Desktop 跨会话被退出，compose 无法连 daemon | `open -a Docker` 后等 socket 出现（有界循环探测），再 `make db-up`；不要重试 compose | 根因修复 | 2026-12-05 |
| 安全 | PM 不带 `project` 参数时可查到全部项目（与 C6 矩阵矛盾） | 裁剪谓词只在显式 project 时校验 | queryAllowed 始终按白名单逐行过滤；白名单空 = 零可见；回归 S5 + smoke 两端点断言 | 根因修复 | 2026-12-05 |
| 安全 | dev 主库审计链 seq 806 断链（WORM 篡改探针留下的历史证据），库外锚定在此库上必然拒绝 | 篡改探针与产品校验共用同一个 dev DB | 锚定单测/冒烟改用独立 PG database（建库 + 迁移 + bootstrap 审计事件），主库断链作为证据保留 | 根因修复 | 2026-12-06 |
| 库 | 用 `search_path=<schema>,public` 做 schema 隔离时，`verify_audit_chain()` 仍解析到 public 版本，读到主库链尾 | SQL 函数解析/绑定与 search_path 的陷阱 | 改为 database 级隔离（DSN 换 Path），不再依赖 search_path | 根因修复 | 2026-12-06 |
| 工具 | MCP stdio 进程在非 TTY / stdin 关闭时立即退出，用「进程存活」判登录成功会假失败 | stdio transport 生命周期由 stdin 决定 | 探针改为断言认证成功日志 + 错误 token 快速失败 | 根因修复 | 2026-12-06 |
| 设计 | `.env` 进程级凭证与 per-user 身份看似矛盾 | per-user 意为「每实例一凭证」，不是「每进程多用户」 | `.env` token 经 authd whoami 换平台 Caller；HTTP/MCP 共用一条认证实现，禁止共享 token | 根因修复 | 2026-12-06 |
| 工具 | FastMCP 4.2.7 不随包提供 `httpx`，`import httpx` 直接 ModuleNotFoundError | 依赖树变化（4.x 换 HTTP 栈） | `pyproject.toml` 显式声明 `httpx>=0.28` 并锁进 `uv.lock` | 根因修复 | 2026-12-06 |
| 工具 | 从仓库根 `uv run --project mcp/aipmp pytest` 报 `No module named 'server'`，`cd mcp/aipmp` 后通过 | pytest rootdir/pythonpath 解析差异 | `make mcp-verify` 固定 `cd mcp/aipmp`；`pyproject.toml` 加 `pythonpath=["."]` | 根因修复 | 2026-12-06 |
| 库 | FastMCP `@mcp.tool` 从类型注解生成 `input_schema`，docstring 成为 `description` | SDK 行为（4.2.7 实测） | 工具签名即契约，参数名/类型不得随意改；证据见 `probes/exploration-fastmcp.md` | 根因修复 | 2026-12-06 |
| 设计 | 旧 Go `annotateRows` 只把 `ext` 放进 `fields` 却标 `untrusted.title=true`，HTTP 实体顶层 `title` 未进 fields | 标注与输出字段不一致 | Python 侧显式把 `title` 放进 `fields`，保持 untrusted 标注与真实响应一致 | 根因修复 | 2026-12-06 |
| 环境 | FastMCP stdio 启动时 banner/日志与工具输出混在同管道，但客户端仍可正常调用 | banner/日志写 stderr，stdout 保留协议 | 本服务日志统一走 stderr；`smoke-mcp.sh` 用工具结果 JSON 做断言，不靠 banner | 根因修复 | 2026-12-06 |
| 环境 | pytest `tmp_path` fixture 建 `/tmp/pytest-of-unknown` 时沙箱 shim 报 `FileExistsError: EEXIST`（5 过 1 环境错，非断言失败） | 宿主已有该目录，shim 的 mkdir 转发语义不幂等 | 测试改用 stdlib `tempfile.TemporaryDirectory()`，断言强度不变；`smoke-mcp.sh` 的 cleanup 在 kill 后 `wait "$p" 2>/dev/null || true` 消费退出状态，消除 Terminated 噪音（`set +m` 无效） | 临时 workaround | 2026-12-06 |

## 禁止事项

- 审计链 `audit_chain` 禁止 UPDATE/DELETE（WORM；篡改测试走「禁触发器→改写→恢复」幂等路径，见 E6 测试）
- 测试不得依赖执行顺序（数据用纳秒后缀隔离）
- DSN/密码不得出现在 Go 代码中（含测试缺省值，allow-hardcode 豁免保持为零）；本地缺省值只放 Makefile/compose/smoke.sh（infra 层），生产凭据由部署方经 `LEDGER_DSN` / `LEDGER_APP_DSN` 注入
- 迁移不得并发执行 DDL：新迁移必须登记进 `schema_migrations` 且幂等（IF NOT EXISTS / ON CONFLICT）
- 触达（touchpoint）投影禁止携带自由文本字段（title/正文类）——类型层 `[]KV` 结构化投影是硬约束
- MCP 写工具（submit_update）在 #8 出口确认前必须保持 `mcp/aipmp` 的 `WRITE_TOOLS_ENABLED=false`（旧 Go 实现已移除）
