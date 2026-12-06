# 探索记录：WORM 库外锚定 + 平台身份认证/MCP 登录 + 个人层访问日志

> 2026-12-06。承接 `docs/design/root-cause-cross-domain-analysis.md` §8 B 类裁决 1/2/3。
> 方法：A 类自取（真源文档 + 代码逐字核对）；本文件是后续实现的唯一事实来源。

## 1. 真源裁定（不是缺口，直接采用）

| 事项 | 真源 | 裁定 |
|---|---|---|
| 库外锚定 | design.md B6 ④ + plan.md hard gate #6 | 哈希链须定期同步到**库外只追加存储（对象存储保留锁）**；孵化期可用本地只追加目录作为等价形态，须留接口给 S3 Object Lock |
| MCP 身份 | plan.md hard gate #7 + design.md C7 纪律 3 | **per-user 身份归因，禁止共享凭据**；共享 token 下个人层访问日志/权限裁剪/可审计同时失效 |
| 个人层访问 | design.md C6 ②⑤ + DRD 附 A | 个人任务明细仅 PM/直属主管可见；访问写日志**且被访问人可查**；前提是 per-user 凭据 |
| 决策归属 | 用户 2026-12-06 裁决 | ①锚定补实现 ②平台支持身份认证，MCP 用对应身份登录，凭证落 mcp `.env`（不入库，上库 `.env.example`）③访问日志补实现。待输入 #6/#7/#8 本轮不取回 |

## 2. 代码真源核对（与文档的差异）

| 观察点 | 现状（逐字） | 差异/结论 |
|---|---|---|
| `internal/ledger/ledger.go:258` | `VerifyAuditChain` 调 DB 函数 `verify_audit_chain()`，只校验哈希链 | 链正确 ≠ 不可抵赖：库外没有副本，高权限改库+重算链仍可无痕。需补锚定 |
| `internal/ledger/ledger.go:154/276` | 审计行 `row_hash = digest(prev_hash ‖ actor ‖ action ‖ payload)`，`advisory_xact_lock(721)` 串行 | 锚定应复用链尾 seq/hash，不另造哈希算法 |
| `cmd/mcpd/main.go:19-21` | `-role` / `-user` / `-projects` 三个 flag，默认 `external-agent` | 与 hard gate #7 直接冲突：任何人改命令行即可冒充；`.env` 若只替换 flag 仍是共享身份 |
| `internal/mcpserver/mcpserver.go:25` | `Caller` 注释「启动参数身份（per-user OAuth 归 v1）」 | 需改为「平台认证交换所得身份」，否则注释与实现一起腐化 |
| `internal/semantic/caller.go:15-17` | HTTP 身份来自 `X-Caller-*` header，`/render` 可经 `?project=` 补充 | 浏览器可任意伪造 header；访问日志记的是假身份就没意义。须在有状态边界（网关）验证 token 后注入可信 header |
| `internal/semantic/semantic.go:43` | `Query` 是唯一出口，`mask` 已按角色遮蔽 owner | 访问日志应挂在 `Query`（唯一出口），不另开旁路 |
| `docs/api.md:8-20` | 明写「v0 演示身份、生产须替换为真实身份源、前端不得伪造」 | 本次就是替换动作，契约须同步改 |
| `scripts/smoke.sh:64-88` | 全部 API 断言靠 `X-Caller-*` 直接注入 | 认证上线后 smoke 必须走「token → 平台验证 → Caller」真实路径，不能绕过 |
| `cmd/semanticd/main.go:44-63` | 直接信任 header（内部服务） | 保留内部信任边界，但外部只经 dashboardd；网关负责 strip 伪造头 |
| `.gitignore` | 仅 node_modules/dist/.workbuddy | 需加 mcp 的 `.env`，保留 `.env.example` 入库 |

## 3. 隐含前提（实现前必须满足）

1. **PG 已就绪**：`make db-up`（compose PG 18.7 @5433），迁移版本表现在 `1,2,3,10`；新增迁移用版本 4/11，不改既有版本。
2. **认证是 token 交换，不是新建用户体系**：平台用 `auth_users`（user_id/role/projects/token_hash）作为唯一凭证源；明文 token 只在配置/`.env` 中，DB 只存 SHA-256。HTTP 与 MCP 共用同一个 `Authenticate` 实现，避免两套口径。
3. **per-user 的落点**：每个 MCP 客户端实例持自己的 `.env`（一份凭证 = 一个 user），启动时向平台 `whoami` 换取 Caller；**禁止共享 token 由凭证归属 + 审计日志可追责保证**，不是靠 flag 声明。进程级 `.env` 与 per-user 不矛盾——per-user 是「每实例一凭证」，不是「每进程多用户」。
4. **可信边界**：浏览器只送 `Authorization: Bearer <token>`；dashboardd 调 `authd /auth/whoami` 验证后**删除**前端送来的 `X-Caller-*` 再注入自身计算的 header；semanticd 仅监听内网、信任网关。
5. **锚定目录**：本地 `anchors/`（可配 `AIPM_ANCHOR_DIR`）作为库外存储；每个锚点固定 seq 文件名、`O_EXCL` 创建、创建后 `0444`，文件间哈希链防删改；生产接 S3 Object Lock 时只替换 store 实现。
6. **访问日志归因**：`Query` 返回 task 行且 `owner` 非空时，为每条被访问 owner 写一条日志（actor/role/subject/entity/project/reason/at），并同步进审计链；被访问人只能查自己的记录（subject = caller.User），主管不可反查。
7. **不扩大范围**：不做 OAuth 交互登录、不做用户管理 UI、不取回 #6/#7/#8 待输入；前端仅做最小 token 输入（localStorage）+ 访问日志展示。

## 4. D 类默认假设（不阻塞，交付时汇总）

- D-T1：dev/fixture token 只用于本地冒烟；生产凭证经 secret 文件注入，不做密码k login。
- D-T2：`authd` 新增为第七个内部服务（端口 8087），由网关反代 `/auth`；semanticd/mcpd 直连它验证。
- D-T3：个人层访问记录仅覆盖 `task` 类型（C6 ② 的「个人任务明细」），不扩到所有实体。
- D-T4：库外锚定本地目录形态是孵化期等效实现；生产 Object Lock 为后续部署决策，不改接口。
- D-T5：MCP 只读工具保持关闭写开关（C2/#8 未确认），本次仅换身份链路。

## 5. 验收探针（Phase 1 停条件）

1. 起 authd + dashboardd：`curl -H 'Authorization: Bearer <dev token>' /auth/whoami` 返回固定 user/role/projects；无 token/错 token 返回 401。
2. 网关注入可信身份：带 token 请求 `/api/metric` 得 count=2；同时伪造 `X-Caller-Role: exec` 仍得 pm 结果（证明 strip 生效）。
3. WORM 锚定：调用一次锚定生成 `anchors/<seq>.json`，校验 OK；篡改锚点文件后校验 FAIL。
4. MCP：mcpd 用临时 `.env` 中的 token 启动成功；错误 token fail-fast。
