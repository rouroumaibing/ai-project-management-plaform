# 执行方案：三项 B 类裁决落地

> 基于 `probes/exploration-triad.md`。结论先行：**先跑通认证链路最小闭环（authd + 网关注入 + MCP .env 登录），再复制到锚定与访问日志**。
> 期望值来源：设计真源（design.md B6 ④ / C6 ②⑤ / C7 3、plan.md gate #6/#7、DRD 附 A）与现有 smoke 实测基线（count=2、task 遮蔽）。

## 0. 完成判据（本轮结束时可判定）

- `make verify` / `make smoke` / `make fe-verify` / `make smoke-fe` 全绿；
- smoke 中断言：token 请求得到 count=2，伪造 `X-Caller-Role: exec` 不生效，401 路径拒绝；
- 锚定：锚点文件生成、校验 OK、篡改文件后校验 FAIL（单测，临时目录）；
- 访问日志：PM 查询 task 后写日志，被访问人可查、他人不可查（单测 + smoke 端点）；
- MCP：`.env` 凭证登录成功，错误凭证 fail-fast，`cmd/mcpd/.env.example` 入库、`.env` 不入库。

## 1. 用例与断言（前置 / 操作 / 断言 / 期望来源）

| # | 用例 | 前置 | 操作 | 断言（期望值来源） |
|---|---|---|---|---|
| U1 | authd 验证凭证 | PG + 迁移 4 | `POST /auth/whoami` Bearer dev token | 200 + `{user,role,projects}` == fixture（设计 C7 3）；错/空 token = 401 |
| U2 | 网关注入可信身份 | authd + dashboardd | 带 token + 伪造 `X-Caller-Role: exec` 请求 `/api/metric` | count=2 且走 pm 路径（现有 smoke 基线 + 设计 C6）；无 token 401 |
| U3 | MCP .env 登录 | 临时 `.env` + authd | mcpd 启动 | 成功（U1 同一凭证源）；篡改 token 后非零退出、错误含 `auth`（设计 C7 3） |
| U4 | WORM 库外锚定 | 审计链非空 | `AnchorChain` → `VerifyAnchor` | 锚点 seq == DB 链尾 seq、head_hash 相等；篡改锚点文件 verify FAIL（design B6 ④） |
| U5 | 个人层访问日志 | task 行 + PM token | `Query(task)` → `GET /api/access-log` | 日志含 actor/subject/entity；subject 本人可查、他人 0 条（design C6 ⑤） |

## 2. 实现分解（每步可独立验收）

1. **auth 基础**（`internal/auth/auth.go` + migration 004）：`User` 定义、`Authenticate(token)`、`LoadUsers` (JSON 文件)、token hash 落库；单测：错 token、未知用户、禁用用户。
2. **authd 服务**（`cmd/authd/main.go`）：只暴露 `/auth/whoami` + `/health`；`-users` 文件默认 `fixtures/auth-users.json`（dev）；flag/env 不写真实凭证。
3. **网关认证中间件**（`cmd/dashboardd/main.go`）：`-auth` 可配，验证 Bearer → strip `X-Caller-*` → 注入可信 header；`/healthz` 与 CORS OPTIONS 不挡；CORS 放行 Authorization。
4. **MCP 登录**（`cmd/mcpd/main.go` + `.env.example` + .gitignore）：解析 `.env`（stdlib 扫描，不引第三方依赖）、调 whoami、以返回 Caller 构造 server；删三个身份 flag。
5. **锚定**（`internal/ledger/anchor.go` + migration/无）：`AnchorChain` / `VerifyAnchor`，文件哈希链 + O_EXCL + 0444；单测临时目录篡改检测。
6. **访问日志**（migration 004 + `ledger.LogPersonalAccess/PersonalAccessFor` + `semantic.Query` hook + `/api/access-log`）：append-only + 审计链同步；单测权限边界。
7. **前端**（`frontend/src/api.ts` + `App.vue`）：token 输入（localStorage）、Bearer 头、callerHeaders 从登录态派生（不再硬编码伪身份）、我的访问记录页。
8. **冒烟与文档**：`scripts/smoke.sh` / `smoke-fe.sh` 改走 token；docs/api.md、README、AGENTS、root-cause 报告处置记录、automation-context 踩坑。

## 3. 运行前提

- PG up（`make db-up`）；fixtures 在 `fixtures/auth-users.json`（dev token 明文，标注禁止生产使用）；
- 七服务端口：8081–8087；冒烟口 18081–18087；
- `AIPM_ANCHOR_DIR` 默认 `anchors/`（ignored）。

## 4. 已采用的默认假设

见 `exploration-triad.md` §4（D-T1..D-T5）：dev token fixture、authd 第七服务、task-only 访问日志、本地锚定等效实现、MCP 写开关继续关闭。

## 5. 待确认项

无（B 类 1/2/3 已裁决；B 类 4 待输入取回本轮不处理，按 D 类保留）。

## 6. 风险与护栏

- **不可逆操作**：无生产数据写入；迁移用 `create table if not exists` + 版本表；锚点 `O_EXCL` 不覆盖；smoke 只改本地 dev DB 的 dev fixture 数据。
- **断言强度**：不得因认证上线而删除原有越权/遮蔽断言；改为带 token 后保留全部断言。
- **既有隐患**：`scripts/smoke.sh` 的 `PIDS=($!)` 只记录最后进程——本轮顺手修为每次后台启动后追加，避免遗留进程干扰新端口。
