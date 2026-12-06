// Package semantic 实现 M3 语义层：唯一数据出口、编译期裁剪谓词、层级遮蔽、指标注册表。
// 设计契约见 docs/design/modules/m3-semantic-layer.md；可见性矩阵见 design.md C6。
package semantic

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// 角色枚举（design.md C6 可见性矩阵）。
const (
	RolePM       = "pm"        // 需求级，可下钻至个人任务层
	RoleDeptLead = "dept_lead" // 项目级，可下钻至迭代与风险层
	RoleExec     = "exec"      // 组合/项目级，可下钻至需求与风险层（无个人任务层）
)

// Caller 是调用者身份（v0：header/flag 显式注入，DEC 假设 D1）。
type Caller struct {
	User     string
	Role     string
	Projects []string // pm 的可见项目清单；dept_lead/exec 为全量
	Groups   []string // ABAC 属性：来自可信网关注入的用户组（不由前端自报）
}

// Engine 是语义层引擎。
type Engine struct {
	store   *ledger.Store
	metrics map[string]Metric
	now     func() time.Time
}

// NewEngine 构造。
func NewEngine(store *ledger.Store) *Engine {
	return &Engine{store: store, metrics: map[string]Metric{}, now: time.Now}
}

// Query 按 C6 矩阵返回裁剪后的实体行。越权 = 空结果 + 审计（防权限探测，契约 §3）。
// 最终返回的个人任务明细必须写访问日志（C6 ⑤）；审计写失败即查询失败，不留无审计的访问。
func (e *Engine) Query(ctx context.Context, caller Caller, f ledger.EntityFilter) ([]ledger.EntityRow, error) {
	rows, err := e.queryAllowed(ctx, caller, f)
	if err != nil {
		return nil, err
	}
	out := e.mask(caller, rows)
	if err := e.logPersonalAccess(ctx, caller, out); err != nil {
		return nil, fmt.Errorf("semantic access audit: %w", err)
	}
	return out, nil
}

// Detail 返回单个实体；走与列表完全相同的 scope 裁剪，越权 = 空结果 + 审计（不暴露存在性）。
func (e *Engine) Detail(ctx context.Context, caller Caller, id, project string) (*ledger.EntityRow, error) {
	if id == "" {
		return nil, fmt.Errorf("entity id required")
	}
	rows, err := e.Query(ctx, caller, ledger.EntityFilter{ID: id, Project: project})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// FieldProvenance 回放某实体某字段的全部来源原值；先确认实体对调用者可见，越权返回空集。
func (e *Engine) FieldProvenance(ctx context.Context, caller Caller, id, project, field string) ([]ledger.Provenance, error) {
	row, err := e.Detail(ctx, caller, id, project)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return []ledger.Provenance{}, nil
	}
	if field == "" {
		return nil, fmt.Errorf("field required")
	}
	return e.store.ProvenanceFor(ctx, id, field)
}

// queryAllowed 执行 scope 裁剪：pm 可见 = 项目白名单 ∪ 可信用户组映射；白名单为空且无组 = 零可见。
// 显式 project 越权 = 空结果 + 审计（防探测）；不带 project 时按白名单逐行过滤，
// 白名单为空 = 零可见项目（docs/api.md：PM 级需提供 X-Caller-Projects）。
// visibleProjects 合并直接授权与用户组属性；用户组来自可信网关头，空组不扩大范围。
func (e *Engine) visibleProjects(ctx context.Context, caller Caller) ([]string, error) {
	if caller.Role != RolePM {
		return nil, nil
	}
	out := append([]string(nil), caller.Projects...)
	if len(caller.Groups) > 0 {
		groupProjects, err := e.store.ProjectsForGroups(ctx, caller.Groups)
		if err != nil {
			return nil, fmt.Errorf("group scope: %w", err)
		}
		for _, p := range groupProjects {
			if !contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

func (e *Engine) queryAllowed(ctx context.Context, caller Caller, f ledger.EntityFilter) ([]ledger.EntityRow, error) {
	projects, err := e.visibleProjects(ctx, caller)
	if err != nil {
		return nil, err
	}
	if caller.Role == RolePM && f.Project != "" && !contains(projects, f.Project) {
		e.auditDenied(ctx, caller, f, "project_not_in_scope")
		return nil, nil
	}
	rows, err := e.store.QueryEntities(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("semantic query: %w", err)
	}
	if caller.Role != RolePM {
		return rows, nil
	}
	allowed := make([]ledger.EntityRow, 0, len(rows))
	for _, r := range rows {
		if contains(projects, r.ScopeProject) {
			allowed = append(allowed, r)
		}
	}
	return allowed, nil
}

// mask 按角色遮蔽个人层字段（C6：可见性随层级递减）。
func (e *Engine) mask(caller Caller, rows []ledger.EntityRow) []ledger.EntityRow {
	if caller.Role == RolePM {
		return rows // PM 全量（个人任务层可见）
	}
	var out []ledger.EntityRow
	for _, r := range rows {
		if caller.Role == RoleExec && r.Type == "task" {
			continue // 公司级：无个人任务层
		}
		r.Owner = "masked" // dept_lead/exec：个人明细遮蔽，聚合粒度不变
		out = append(out, r)
	}
	return out
}

func (e *Engine) auditDenied(ctx context.Context, caller Caller, f ledger.EntityFilter, reason string) {
	payload, _ := json.Marshal(map[string]string{
		"user": caller.User, "role": caller.Role, "project": f.Project, "reason": reason,
	})
	_ = e.store.AppendAuditEvent(ctx, caller.User, "semantic_denied", "", string(payload))
}

// ErrForbidden 表示访问日志只许被访问人本人查询。
var ErrForbidden = fmt.Errorf("forbidden: access log visible only to the subject")

// logPersonalAccess 为最终返回给调用者的每条个人任务明细写访问日志（C6 ⑤）。
// 只有能看到个人层的 PM 身份会产生记录；越级用户的 owner 已被 mask，不构成访问。
func (e *Engine) logPersonalAccess(ctx context.Context, caller Caller, rows []ledger.EntityRow) error {
	if caller.Role != RolePM || caller.User == "" {
		return nil
	}
	for _, r := range rows {
		if r.Type != "task" || r.Owner == "" || r.Owner == "masked" {
			continue
		}
		if err := e.store.LogPersonalAccess(ctx, caller.User, caller.Role, r.Owner,
			r.ID, r.ScopeProject, "personal_task_detail"); err != nil {
			return err
		}
	}
	return nil
}

// PersonalAccessFor 只允许被访问人查自己的记录（医疗病历式审计，C6 ⑤）。
func (e *Engine) PersonalAccessFor(ctx context.Context, caller Caller, subject string) ([]ledger.PersonalAccess, error) {
	if subject == "" || caller.User != subject {
		return nil, ErrForbidden
	}
	return e.store.PersonalAccessFor(ctx, subject)
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// ---------- 指标注册表（契约 §5：指标只有一个实现，口径回归测试兜底）----------

// Metric 是注册指标的定义（开放规范不锁版本，兜底 = 注册表唯一实现 + 回归测试）。
type Metric struct {
	Name        string   `json:"name"`
	EntityType  string   `json:"entity_type"`
	Statuses    []string `json:"statuses,omitempty"`     // 空 = 不过滤
	ExtSeverity []string `json:"ext_severity,omitempty"` // 空 = 不过滤（severity 在 ext JSONB）
	Description string   `json:"description"`
}

// RegisterMetric 注册指标；重名以最后一次为准（口径变更必须显式重注册，不可隐式漂移）。
func (e *Engine) RegisterMetric(m Metric) error {
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("metric name required")
	}
	if m.EntityType == "" {
		return fmt.Errorf("metric %s: entity_type required", m.Name)
	}
	e.metrics[m.Name] = m
	return nil
}

// RegisteredMetrics 返回全部已注册指标名（未注册指标报错时给出可选项）。
func (e *Engine) RegisteredMetrics() []string {
	var out []string
	for name := range e.metrics {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Aggregate 计算指标（按调用者裁剪后计数——指标口径与权限裁剪正交）。
func (e *Engine) Aggregate(ctx context.Context, caller Caller, metricName, project string) (int, error) {
	m, ok := e.metrics[metricName]
	if !ok {
		return 0, fmt.Errorf("metric %q not registered (available: %s)", metricName, strings.Join(e.RegisteredMetrics(), ", "))
	}
	rows, err := e.queryAllowed(ctx, caller, ledger.EntityFilter{Project: project, Type: m.EntityType})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, r := range rows {
		if len(m.Statuses) > 0 && !contains(m.Statuses, r.Status) {
			continue
		}
		if len(m.ExtSeverity) > 0 && !contains(m.ExtSeverity, ledger.SeverityOf(r.Ext)) {
			continue
		}
		count++
	}
	return count, nil
}
