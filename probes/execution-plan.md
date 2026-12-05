# Phase 2 执行方案 — M1 账本首闭环

> 依据：`probes/exploration.md`（唯一事实来源）+ `docs/design/modules/m1-ledger.md`（设计契约）+ DEC-4。
> 目标：一个可独立验收的最小闭环——**信封实体写入 → 审计链追加 → as-of 时点查询 → 双层 WORM 拒绝 → 篡改检出**，全部以 Go 单测断言。

## 0. 完成判据（Phase 0 定死，不可放宽）

`go test ./internal/ledger/ -v` 全绿，且测试覆盖下述 E1–E7 全部用例；篡改测试由**高权限连接真实执行篡改动作**后断言「校验函数检出」，不允许跳过或 mock 掉篡改步骤。

## 1. 用例拆解（前置 / 操作 / 断言）

| # | 用例 | 前置 | 操作 | 断言（期望值来源） |
|---|---|---|---|---|
| E1 | 迁移与角色初始化 | compose PG 就绪 | 执行 migrations/001（扩展/表/函数/触发器/角色/授权） | 无错；`ledger_app` 可 INSERT 实体表；表结构含信封必填列（设计文档 B2） |
| E2 | 信封完整写入（正向） | E1 | `ledger.CreateEntity(ctx, Entity{...全必填})` | 返回 id；audit 链 +1 行（来源：P2/P3 探针）；field_history 首行（来源：P4 探针） |
| E3 | 信封校验拒绝（负向） | E1 | 缺 `source_ref` / 缺 `owner` 写入 | 返回校验错误（**应用层显式校验**，来源：design.md B1「状态机由服务层校验」）；库里无新增行 |
| E4 | as-of 时点查询 | E2 | 更新同一实体 status 两次 → `QueryAt(t)` 三个时点 | t0 无记录、t1 旧值、t2 新值（来源：P4 探针） |
| E5 | WORM 双层拒绝 | E2 | ledger_app 连接 UPDATE / DELETE 审计链 | 两次均报错，错误含 `permission denied` 或 `WORM`（来源：P2a/P2d 探针） |
| E6 | 篡改检出（负向，硬 gate 子集） | E2 | **postgres 连接**禁触发器 → UPDATE 审计行 → 恢复触发器 → 调 `VerifyAuditChain()` | 检出被篡改 seq，`hash_ok=false`（来源：P3b/P3d 探针） |
| E7 | 用例独立性 | — | 乱序执行全部用例 | 每用例自建数据（uuid 隔离），无顺序依赖（skill 铁律：乱序也能过） |

## 2. 代码结构（按铁律 5：不过度拆分）

```
migrations/001_ledger.sql      # E1 的 SQL（唯一 DDL 入口）
internal/ledger/
  ledger.go                    # 实体定义 + 信封校验 + CreateEntity/UpdateEntity/QueryAt/VerifyAuditChain
  config.go                    # 连接配置 LoadConfig（env 注入，代码零 DSN 字面量；2026-12-05 用户纠偏后整改）
  ledger_test.go               # E1–E7 全部用例
  config_test.go               # LoadConfig 单测（缺项列全/透传/空白视为缺失）
```

单包多文件，不建多余抽象层；`pgx/v5` 直连，无 ORM（D 类假设）。

## 3. 运行前提清单

1. Docker Desktop 运行中 + `make db-up`（PG 18.7 @127.0.0.1:5433）
2. Go 1.27（已探测）；模块依赖 `github.com/jackc/pgx/v5`
3. **DSN 全部经环境变量 `LEDGER_DSN` / `LEDGER_APP_DSN` 注入，Go 代码零字面量**（2026-12-05 用户纠偏后整改）；本地缺省值由 Makefile（infra 层）提供，`make test` / `make verify` 自动注入，跨环境直接 export 覆盖

## 4. 待确认项

无（B 类缺口已在上轮集中提问解决：任务范围 / PG 供给 / 远端仓库均有人答复）。

## 4b. 已采用的默认假设（D 类，交付后请人确认）

| # | 假设 | 依据 |
|---|---|---|
| D1 | go module 名 = `github.com/rouroumaibing/ai-project-management-plaform` | 远端仓库 URL |
| D2 | pgx v5，无 ORM | 探索 + 团队栈惯例 |
| D3 | 迁移用单文件顺序编号，不引迁移框架 | 首闭环最小化；后续可换 golang-migrate |
| D4 | 审计链哈希 = `digest(prev_hash::text ‖ actor ‖ action ‖ payload::text, 'sha256')` | P3 探针验证的表达式；正式版可改规范化 JSON 序列化（记录在踩坑） |
| D5 | ledger_app 密码 `app_local_dev` 仅本地 compose/Makefile（infra 层），**Go 代码零 DSN 字面量（含 allow-hardcode 豁免，已清零）**；生产凭据由部署方经环境变量注入 | 2026-12-05 用户纠偏「数据库对接应可配置」后整改 |
| D6 | compose 端口 5433（避开本机可能占用） | 探索期即用此端口 |

## 5. 资源闭环

- PG 容器/卷：compose 生命周期管理，`docker compose down` 释放（卷保留，探索表清理脚本随迁移交付）
- 测试内建的探针清理：`probes` 表在 001 迁移中 DROP IF EXISTS（E1 顺带清理探索遗留）
- Go 连接池：测试结束由 `t.Cleanup` 关闭，无跨用例泄漏
