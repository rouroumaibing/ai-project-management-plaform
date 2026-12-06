# 浏览器登录方案裁决：会话 Cookie，而非前端 token

## 1. 底层需求

用户要的是「打开页面、输入账号密码、进入工作台」，不是让使用者先去 JSON 文件里复制一段 token。
原实现把开发调试口当成了登录页：前端把 Bearer token 存 localStorage，身份归属完全依赖使用者手工拿到的字符串。
这不是登录体验，也把长期凭证暴露给了浏览器脚本。

## 2. 跨域对照

| 方案 | 出处 | 结论 |
|---|---|---|
| Password Grant（用户名密码直接换 token） | OAuth Security BCP / RFC 9700 | 已禁用、OAuth 2.1 删除；第一方应用也不例外 |
| Implicit / 浏览器长期持 token | RFC 10017 | 已弃用；token 暴露在 URL/脚本可读存储 |
| Authorization Code + PKCE | RFC 10017 / OAuth 2.1 | 第三方/跨域浏览器的标准答案；需要 IdP 与重定向链路 |
| **同源第一方 Web：Session Cookie** | RFC 10017 §6.1 | **本场景最优**：组件少、攻击面小、天然可接 MFA/SSO |

生产形态仍有 IdP（DDR-006）：届时由 IdP 完成认证，网关/BFF 把 IdP 会话映射成本平台会话；
孵化期先用平台自带的账号密码入口，但**不把 token 交给浏览器**，因此后续替换 IdP 不需要前端重写。

## 3. 落地形态

- `POST /auth/login`：账号密码 → bcrypt 校验 → 8 小时服务端会话 → `HttpOnly + SameSite=Strict` Cookie。
- `GET /auth/session`：前端启动/刷新时问「我是谁」；401 就显示登录页。
- `POST /auth/logout`：删除服务端会话并清 Cookie，旧 Cookie 立即失效。
- 网关 `dashboardd` 仍负责 strip 并注入可信 `X-Caller-*`；Cookie 与 Bearer 走同一身份注入链。
- MCP/CLI 继续用各自 `.env` 的个人 Bearer token，与浏览器会话互不混用。
- 口令失败 5 次锁定 15 分钟（单机；生产多副本要换成分布式限流）。
- 生产 `AIPM_COOKIE_SECURE=true` 时启用 `Secure` 与 `__Host-` 前缀，`deploycheck` 强制校验。

## 4. 不做什么

- 不在 localStorage 存 token；不让前端构造 `X-Caller-*`。
- 不把演示口令写进生产配置；`fixtures/auth-users.json` 只用于本地。
- 不在孵化期承诺 IdP 已完成：真实 IdP 交互仍属 DDR-006。
