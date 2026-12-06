# M7 Spec 看板（spec dashboard）设计文档

> 依据：vision §四.4、P3、plan.md M1（Spec 看板 v0）。设计基线：docs/design v0.5。

## 1. 设计目的

「平台负责数据归一化，PM 负责呈现定义」——呈现不能由平台预置报表包办（竞品模式），PM 的看板需求多样且随项目变化。当前系统无呈现层。本设计目的：让 PM 用**文件形式**（可 diff、可 review、可进 Git）定义看板，平台渲染时按查看者权限切片，非前端 PM 10 分钟内可从 Spec 得到可用看板（gate，真实 PM 测试）。

## 2. 核心方案

一句话：**Spec = 声明式 YAML 文件（组件 + 指标/实体引用 + 布局），Git 管理版本；渲染管线 = 解析校验 → 语义层取数 → 权限切片 → 组件渲染；同一 Spec 不同角色看到不同切片。**

渲染流程（输入/处理/输出/责任方）：

```
① PM 编辑 spec 文件（本地 Git 工作流，协同编辑明确延后——plan.md 明确不做）
② 保存触发解析校验：语法错误 → 行级定位报错；引用的指标未注册 / 实体字段不存在 → 字段标红 + 缺失清单
③ 渲染请求：查看者身份 → 语义层 Query/Aggregate（Spec 内引用的每个指标/实体一次编译）
④ 权限切片在语义层发生（本层不自建权限）；结果附 freshness → 组件展示新鲜度标记
⑤ 渲染输出：HTML 片段组装（v0 服务端渲染，无前端框架依赖）
```

## 3. 设计逻辑

**取舍 1：Spec-as-file 而非在线编辑器。** 文件天然获得 diff/review/回滚/离线编辑；协同编辑（CRDT）成本高且 plan.md 已明确延后。代价是 PM 需要 Git 基础——用「本地预览 + 保存即校验」降低门槛，gate 用真实 PM 验证 10 分钟可用性，不过则回头改善工具链而非换方案。

**取舍 2：声明式引用指标而非内嵌计算式。** 计算式进 Spec 会导致口径第二实现（P3 被绕过）；Spec 只能引用 `RegisterMetric` 注册过的指标——口径错误在 M3 的回归测试里修一次，所有看板受益。

**取舍 3：服务端渲染而非重前端框架。** v0 组件类型有限（KPI 卡/表格/过滤列表），服务端渲染部署简单、权限切片天然在服务端；交互增强（下钻）后端再引入前端组件库。

## 4. 核心数据结构

```yaml
# spec 文件示例：迭代风险总览.spec
title: 迭代风险总览
scope: project:A            # 可选：默认范围（查看者权限仍最终裁剪）
components:
  - type: kpi_card          # kpi_card / table / signal_list / freshness_banner
    metric: risks_open_s0s1 # 必须是 M3 注册指标
    dims: [project]
  - type: table
    entities: risk
    filter: { status: [open, mitigating] }
    columns: [title, severity, owner, due_date]
  - type: signal_list
    filter: { status: [new, triaged] }
layout: { cols: 2, order: [kpi_card, table, signal_list] }
```

```go
type Spec struct {
    Title      string
    ScopeHint  string          // 仅提示，权限最终由语义层裁剪
    Components []ComponentSpec // type + 引用 + 过滤
    Layout     Layout
}
type RenderContext struct { Viewer Caller; Spec Spec }
```

## 5. 接口定义

```go
/// 校验 Spec：语法 + 引用完整性（指标已注册/字段存在）；返回行级错误清单
func ValidateSpec(ctx, raw []byte) (errs []SpecError, err error)

/// 渲染：解析 → 语义层取数（每组件一次）→ 权限切片（语义层内）→ HTML 片段
/// 结果附 freshness 标记；引用指标未注册 → 组件降级为错误卡而非整页失败
func Render(ctx, viewer Caller, raw []byte) (html string, warns []string, err error)

/// Spec 登记与默认看板设置：登记进 Git 仓库索引；设为默认 = 项目工作台默认视图
func RegisterSpec(ctx, path string) error
func SetDefaultSpec(ctx, projectScope, path string) error
```

协作总结：PM 用 `ValidateSpec` 即时校验 → `Render` 按查看者身份出图 → `RegisterSpec/SetDefaultSpec` 管理生效范围。取数全部经 M3，本层无独立数据访问。

## 6. 端到端验证与资源闭环

**端到端路径**：PM 新建 spec（引用 risks_open_s0s1 + risk 表格）→ `ValidateSpec` 通过 → `RegisterSpec` + 设为默认 → 公司级领导打开 → 看到项目级 KPI（无个人明细列）；PM 打开同一 Spec → 多出个人任务列 → 两角色渲染结果差异即权限切片生效的可观测证据 → 渲染请求审计各 1 条。**异常分支判定**：删掉某指标注册 → 看板该组件变错误卡「指标未注册」，其余组件正常（部分降级）；Spec 语法错 → 保存即行级报错，不产出半渲染页。

**资源闭环**：渲染无状态（每次按需取数）；Spec 文件本体由 Git 仓库持有（平台不另存副本，防双真相）；渲染缓存按 (spec hash, viewer scope, freshness) 键控、freshness 变化即失效——不缓存过期数据冒充实时。

## 7. 设计自洽检查（非实现验收）

- 概念一致性：展示值/scope/盲区 标记沿用全局概念空间；「看板」为本层概念 ✅
- 层次一致性：口径在 M3、权限切片在 M3、本层只做声明解析与组装 ✅
- 接口完备性：校验、渲染、登记、默认设置均对应设计逻辑场景 ✅
- 安全性：切片不自建、Spec 内无计算式可绕口径、降级不泄露未注册指标名以外信息 ✅
- 可靠性：部分降级而非整页失败；Git 为唯一 Spec 真相源 ✅
- 可测试性：真实 PM 10 分钟任务即 gate；同 Spec 多角色差异可断言 ✅
- 可调试性：渲染 warns 返回全部降级原因 ✅

## 8. 变更历史

| 日期 | 变更内容 | 原因 |
|---|---|---|
| 2026-12-05 | 初版 | 从 vision §四.4 与 plan.md M1 落地为模块设计 |

## 9. 实现状态（as-built，2026-12-06）

> 本节只登记当前态，不修改 §1–§8 的 as-designed 正文；偏差见 `../deviations/`。

| 项 | 状态 | 证据 / 落点 |
|---|---|---|
| Spec 即文件（Git 管理） | 已实现（启动参数形态） | `internal/spec/spec.go` 从 `-spec` 指向 YAML，启动期 Validate fail-fast；`RegisterSpec`/`SetDefaultSpec` 见 `registry.go`；DDR-007 |
| 看板渲染 + 权限切片 | 已实现 | `TestRender_DataSurfaceForFrontend`、`TestRender_PermissionSlicing`、`TestLoad_GitManagedSpecFile` |
| 前端独立工程 + SSR 保留 | 已实现（架构决策） | `frontend/` Vite + Vue3 + TS；`dashboardd` 纯 API 网关；DEC-8 / DDR-005 |
| 渲染缓存（spec hash / viewer scope / freshness） | 已实现 | `internal/spec/registry.go` 缓存键含 spec 内容、user/role/projects/groups、30 秒 freshness bucket；`TestRegistry_DefaultSwitchAndCacheScope`；DDR-007 |
| UI 剩余页 + 轮询 + untrusted 标注 | 已实现 | `frontend/src/views/` 七页、列表轮询、`isUntrusted()` 字段级标记；DDR-007 |
