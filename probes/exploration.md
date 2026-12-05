# Phase 1 真实探索记录 — M1 账本首闭环

> 环境：macOS + Docker Desktop 29.6.2 + PostgreSQL 18.7（docker compose，127.0.0.1:5433，db=ledger）。
> 本文件是后续方案的唯一事实来源。探针脚本：`probes/001-worm-probes.sql`（+ 内联探针，原始输出见会话，结论以本文件为准）。

## 一、探针结果对照表（操作 → 实际响应 → 结论）

| # | 操作 | 实际响应 | 结论 |
|---|---|---|---|
| P1a | JSONB 含 `@>` 过滤 + GIN 索引，2 行表 | `Seq Scan`，无索引命中 | 小表规划器不选 GIN（正常阈值行为，非契约失败） |
| P1b | 同查询，5000 行 + ANALYZE，count 全表聚合 | 仍 `Seq Scan` | 聚合需读全行，规划器合法选择 |
| P1c | 高选择性过滤 + LIMIT 20，`enable_seqscan=off` | **`Bitmap Index Scan on p1_ext_gin`** | **GIN 索引真实可用**；JSONB `@>` 走索引成立 |
| P2a | ledger_app UPDATE 审计行（GRANT 仅 SELECT/INSERT） | `ERROR: permission denied for table p2_audit` | **权限层 WORM 生效** |
| P2b | ledger_app DELETE 审计行 | `ERROR: permission denied` | 权限层 WORM 生效 |
| P2c | ledger_app CREATE TABLE | `ERROR: permission denied for schema public` | **应用角色无 DDL**（REVOKE CREATE ON SCHEMA 生效） |
| P2d | postgres（超级用户）UPDATE 审计行 | `ERROR: audit rows are append-only (WORM): UPDATE on p2_audit blocked` | **触发器层对含超级用户在内的所有角色生效** |
| P3b | postgres `ALTER TABLE ... DISABLE TRIGGER` 后 UPDATE | `UPDATE 1` 成功，`actor='tampered-by-superuser'` 落库 | **证实设计文档声明：超级用户可禁触发器绕过 → 单靠库内机制不构成 WORM，哈希链 + 库外锚定必要** |
| P3c | 哈希链插入 2 节点 + lag 重算校验 | `prev_ok=t, hash_ok=t`（两行） | **SHA-256 哈希链在 PG 内可用**（pgcrypto `digest`） |
| P3d | 篡改 seq=2 payload 后校验 | `1\|t`、`2\|f` | **篡改检出成立**（负向用例） |
| P4 | 字段历史 valid_from/valid_to 区间查询 | as-of 2 天前=`in_progress`，now=`blocked` | **as-of 时点查询模式成立** |

## 二、与文档/预期不一致的地方

| # | 预期（来自设计文档） | 实际 | 处置 |
|---|---|---|---|
| 1 | PG 18 容器挂载 `/var/lib/postgresql/data` | 镜像 18+ 改为挂载 `/var/lib/postgresql`（子目录布局），旧路径启动即崩 | compose 已修正（docker-library/postgres PR 1259） |
| 2 | 「触发器强制，任何角色不可改」的旧表述 | 触发器拦得住超级用户的普通 UPDATE，但拦不住 `DISABLE TRIGGER` | 与 v0.5 已修正的四层纵深一致，探针为"篡改测试 gate"提供了真实依据 |
| 3 | — | psql `-c` 多语句在**单个事务**中执行：中途任一语句报错 → 前面已成功的建表/插入**整体回滚**（P3 首次建表被回滚，`p3_chain` 消失） | 探针与后续迁移脚本必须**每条事务拆分**或显式控制事务边界 |

## 三、前提清单（隐含前提，方案必须显式覆盖）

1. Docker Desktop 必须先启动（`open -a Docker`，等待 daemon 就绪约 20–200s）
2. compose 挂载路径：PG 18+ 用 `/var/lib/postgresql`
3. `pgcrypto` 扩展需显式 `CREATE EXTENSION`（哈希链依赖）
4. 应用角色三件套：`CREATE ROLE ledger_app LOGIN` + `GRANT SELECT, INSERT` + `REVOKE CREATE ON SCHEMA public`
5. WORM 双层：触发器（拦所有角色 UPDATE/DELETE）+ 权限（拦应用角色）；**超级用户绕过面由哈希链检出兜底**（P3b/P3d 已验证）
6. GIN 索引在数据量小/低选择性时规划器不选——验收断言不得用「EXPLAIN 必须出现 Index Scan」这种脆弱断言，改用功能断言（查询结果正确性）
7. 探针表（p1/p2/p3/p4）是探索期遗留，交付前清理；`ledger_app` 密码 `app_local_dev` 仅限本地 compose
8. Go 侧 DSN：`postgres://postgres:postgres@127.0.0.1:5433/ledger`（本地开发值，经环境变量注入，不写死进代码）
