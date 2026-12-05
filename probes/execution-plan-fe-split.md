# 执行方案：前后端分离（fe-split）

> Phase 2。依据 probes/exploration-fe-split.md。B 类裁决（2026-12-05 用户确认）：
> ① 前端 Vite+Vue3+TS 工程；② dashboardd 移除静态托管变纯 API 网关；③ 同仓 `frontend/` 目录。

## 完成判据

`make verify`（Go 门）+ `make fe-verify`（vue-tsc + vite build）+ `make smoke` 全绿；
`pnpm dev` 起前端（:5173）后，curl 经 Vite proxy 取到 `/api/metric`、`/connect/blindspots`、`/render` 真实数据；
dashboardd `GET /` 返回 404（不再托管静态文件）、`/healthz` 返回 ok。

## 步骤拆解（每步独立可验收）

### Phase 3 冒烟（最小闭环）：dashboardd 纯网关化
1. `cmd/dashboardd/main.go`：删 `-web` flag 与 `http.FileServer`；加 `/healthz`；加 CORS 中间件
   （`-cors-origins` flag，逗号分隔，缺省 `http://localhost:5173,http://127.0.0.1:5173`；仅对浏览器面路由 `/api/ /connect/ /render` 生效）。
2. `scripts/smoke.sh`：dashboardd 启动参数去 `-web=web`；`wait_http` 改打 `/healthz`。
3. 断言：`make smoke` 全绿；`curl -i :18086/` 返回 404。

### Phase 4 批量
1. `frontend/` 工程（pnpm，手写配置非脚手架，依赖最小集：vue + vue-router；dev: vite + @vitejs/plugin-vue + typescript + vue-tsc）。
2. `vite.config.ts`：proxy `/api /connect /render` → `http://127.0.0.1:8086`；端口 5173。
3. `src/`：`api.ts`（类型化客户端 + 演示身份切换，保留 X-Caller-*）；`router.ts`；views：
   `Workbench.vue`（KPI + 盲区横幅 + 风险/信号表）、`Signals.vue`（evidence 并陈）、`Board.vue`（/render iframe，fetch+srcdoc 注入身份头）。
   样式与交互从旧页面 1:1 迁移（Jira 风格不变）。
4. `docs/api.md`：契约文档（探索记录 §2 为蓝本）。
5. 删 `web/`；Makefile 加 `fe-verify`（pnpm -C frontend typecheck+build）；automation-context.md 更新启动说明。

## 运行前提

Docker（make db-up）、Go 工具链、node/pnpm（已核实 v22.23.4 / 11.10.0）。

## 已采用的默认假设（D 类，交付后确认）

- D-fe1 前端 dev 端口 5173（Vite 缺省）。
- D-fe2 CORS 缺省仅放行 localhost:5173 两形态；生产 origin 清单由部署方经 flag 注入。
- D-fe3 看板页以 iframe+srcdoc 嵌 `/render`；后续若需深度交互再原生组件化（M7 取舍 3 一致）。
- D-fe4 生产部署拓扑（nginx/对象存储 + CORS 或反代同源）本期不定，dev 以 Vite proxy 为准。
- D-fe5 包管理用 pnpm（与用户博客工程习惯一致）。

## 待确认项

无（B 类已一轮问清）。

## 禁区

- `/render` SSR 逻辑不动（M7 核心能力）；审计链 WORM 不涉及；Go 代码零 DSN 字面量纪律不变。
