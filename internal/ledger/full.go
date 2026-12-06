package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 本文件收敛 design.md B1 #3 / B4 / B5 / B5b 与 M2 游标的当前态实现：
// ext schema 注册、实体关系、补齐建议、来源冲突检测、断点续传、用户组属性。
// 全部经账本唯一写入口，不新增第二套连接或版本表。

// ExtSchema 是扩展字段的注册项（名称/类型/语义/版本/是否必填）。
type ExtSchema struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Semantic string `json:"semantic"`
	Version  int    `json:"version"`
	Required bool   `json:"required"`
}

var extKinds = map[string]bool{
	"string": true, "number": true, "boolean": true, "date": true, "array": true, "object": true,
}

// RegisterExtSchema 注册或更新扩展字段 schema（只增语义版本，不删除历史）。
func (s *Store) RegisterExtSchema(ctx context.Context, name, kind, semantic string, version int, required bool) error {
	if strings.TrimSpace(name) == "" || !extKinds[kind] || version < 1 {
		return fmt.Errorf("invalid ext schema: name=%q kind=%q version=%d", name, kind, version)
	}
	_, err := s.pool.Exec(ctx, `
		insert into ext_schemas (name, kind, semantic, version, required)
		values ($1, $2, $3, $4, $5)
		on conflict (name) do update set kind = excluded.kind, semantic = excluded.semantic,
			version = excluded.version, required = excluded.required`,
		name, kind, semantic, version, required)
	return err
}

// ExtSchemas 返回全部注册项（按名称稳定排序）。
func (s *Store) ExtSchemas(ctx context.Context) ([]ExtSchema, error) {
	rows, err := s.pool.Query(ctx, `select name, kind, semantic, version, required from ext_schemas order by name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExtSchema
	for rows.Next() {
		var x ExtSchema
		if err := rows.Scan(&x.Name, &x.Kind, &x.Semantic, &x.Version, &x.Required); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ValidateExt 按注册表校验扩展字段：strict=true 时未注册键一律拒绝。
func (s *Store) ValidateExt(ctx context.Context, ext map[string]any, strict bool) error {
	schemas, err := s.ExtSchemas(ctx)
	if err != nil {
		return err
	}
	byName := map[string]ExtSchema{}
	for _, x := range schemas {
		byName[x.Name] = x
	}
	var problems []string
	for k, v := range ext {
		x, ok := byName[k]
		if !ok {
			if strict {
				problems = append(problems, fmt.Sprintf("unregistered ext key %q", k))
			}
			continue
		}
		if v == nil {
			continue
		}
		bad := false
		switch x.Kind {
		case "string", "date":
			_, bad = v.(string)
			bad = !bad
		case "number":
			switch v.(type) {
			case float64, int, int64, float32:
			default:
				bad = true
			}
		case "boolean":
			_, bad = v.(bool)
			bad = !bad
		case "array":
			switch v.(type) {
			case []any, []string, []Evidence:
			default:
				bad = true
			}
		case "object":
			switch v.(type) {
			case map[string]any:
			default:
				bad = true
			}
		}
		if bad {
			problems = append(problems, fmt.Sprintf("ext %q expects %s", k, x.Kind))
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		return fmt.Errorf("ext schema violation: %s", strings.Join(problems, "; "))
	}
	return nil
}

// EntityLink 是实体间的显式关系（不修改实体正文，只追加关系边）。
type EntityLink struct {
	FromID    string `json:"from_id"`
	ToID      string `json:"to_id"`
	Relation  string `json:"relation"`
	CreatedBy string `json:"created_by"`
}

// LinkEntities 追加关系边；幂等键 = (from,to,relation)。
func (s *Store) LinkEntities(ctx context.Context, fromID, toID, relation, actor string) error {
	if strings.TrimSpace(relation) == "" {
		return fmt.Errorf("relation required")
	}
	_, err := s.pool.Exec(ctx, `
		insert into entity_links (from_id, to_id, relation, created_by)
		values ($1::uuid, $2::uuid, $3, $4)
		on conflict (from_id, to_id, relation) do nothing`, fromID, toID, relation, actor)
	return err
}

// LinksFor 返回以该实体为起点或终点的关系边。
func (s *Store) LinksFor(ctx context.Context, entityID string) ([]EntityLink, error) {
	rows, err := s.pool.Query(ctx, `
		select from_id::text, to_id::text, relation, created_by from entity_links
		where from_id = $1::uuid or to_id = $1::uuid order by created_at`, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EntityLink
	for rows.Next() {
		var l EntityLink
		if err := rows.Scan(&l.FromID, &l.ToID, &l.Relation, &l.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SetInitiativeRequirements 用给定需求集合覆盖 initiative.requirements[]（在同一事务内写审计）。
func (s *Store) SetInitiativeRequirements(ctx context.Context, initiativeID string, requirementIDs []string, actor string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `delete from initiative_requirements where initiative_id = $1::uuid`, initiativeID); err != nil {
		return err
	}
	for _, rid := range requirementIDs {
		if _, err := tx.Exec(ctx, `
			insert into initiative_requirements (initiative_id, requirement_id, created_by)
			values ($1::uuid, $2::uuid, $3)`, initiativeID, rid, actor); err != nil {
			return err
		}
	}
	if err := appendAudit(ctx, tx, actor, "set_initiative_requirements", initiativeID,
		fmt.Sprintf(`{"count":%d}`, len(requirementIDs))); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RequirementsFor 返回 initiative 关联的需求 id（稳定排序）。
func (s *Store) RequirementsFor(ctx context.Context, initiativeID string) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`select requirement_id::text from initiative_requirements where initiative_id = $1::uuid order by requirement_id`, initiativeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Suggestion 是一条补齐建议（只建议，不派任务）。
type Suggestion struct {
	Owner    string `json:"owner"`
	EntityID string `json:"entity_id"`
	Field    string `json:"field"`
	Reason   string `json:"reason"`
}

// weekStart 返回 UTC 周一零点（周上限按自然周切分）。
func weekStart(now time.Time) time.Time {
	d := (int(now.Weekday()) + 6) % 7
	return time.Date(now.Year(), now.Month(), now.Day()-d, 0, 0, 0, 0, time.UTC)
}

// BuildSuggestions 扫描项目实体，按 owner 聚合必填缺失，每人每周不超过 weeklyCap，超出顺延。
// 幂等：同周同 owner 批量只建一次，条目按 (batch,entity,field) 去重。
func (s *Store) BuildSuggestions(ctx context.Context, actor, project string, weeklyCap int) ([]Suggestion, error) {
	if weeklyCap <= 0 {
		weeklyCap = 5
	}
	schemas, err := s.ExtSchemas(ctx)
	if err != nil {
		return nil, err
	}
	var required []string
	for _, x := range schemas {
		if x.Required {
			required = append(required, x.Name)
		}
	}
	rows, err := s.QueryEntities(ctx, EntityFilter{Project: project})
	if err != nil {
		return nil, err
	}
	byOwner := map[string][]Suggestion{}
	for _, r := range rows {
		if r.Type == "signal" {
			continue
		}
		for _, f := range required {
			v, ok := r.Ext[f]
			if ok && fmt.Sprintf("%v", v) != "" {
				continue
			}
			owner := r.Owner
			if owner == "" {
				owner = "unassigned"
			}
			byOwner[owner] = append(byOwner[owner], Suggestion{
				Owner: owner, EntityID: r.ID, Field: f, Reason: "missing_required_ext:" + f,
			})
		}
	}
	owners := make([]string, 0, len(byOwner))
	for o := range byOwner {
		owners = append(owners, o)
	}
	sort.Strings(owners)
	week := weekStart(time.Now().UTC())
	var out []Suggestion
	for _, owner := range owners {
		items := byOwner[owner]
		sort.Slice(items, func(i, j int) bool { return items[i].EntityID < items[j].EntityID })
		deferred := 0
		if len(items) > weeklyCap {
			deferred = len(items) - weeklyCap
			items = items[:weeklyCap]
		}
		_ = deferred // 顺延部分不写建议；下轮仍按同一规则重算，不轰炸
		var batchID int64
		err := s.pool.QueryRow(ctx, `
			insert into suggestion_batches (project, owner, week, created_by)
			values ($1, $2, $3, $4)
			on conflict (project, owner, week) do update set created_by = excluded.created_by
			returning id`, project, owner, week, actor).Scan(&batchID)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if _, err := s.pool.Exec(ctx, `
				insert into suggestion_items (batch_id, entity_id, field, reason)
				values ($1, $2::uuid, $3, $4)
				on conflict (batch_id, entity_id, field) do nothing`,
				batchID, item.EntityID, item.Field, item.Reason); err != nil {
				return nil, err
			}
			out = append(out, item)
		}
	}
	return out, nil
}

// ProvenanceConflict 是同实体同字段多来源原值不一致（B5b：保留原值，生成 signal）。
type ProvenanceConflict struct {
	EntityID string `json:"entity_id"`
	Field    string `json:"field"`
	SourceA  string `json:"source_a"`
	ValueA   string `json:"value_a"`
	SourceB  string `json:"source_b"`
	ValueB   string `json:"value_b"`
}

// ProvenanceConflicts 返回项目内全部显式冲突对（按 source_system 排序稳定输出）。
func (s *Store) ProvenanceConflicts(ctx context.Context, project string) ([]ProvenanceConflict, error) {
	rows, err := s.pool.Query(ctx, `
		select p1.entity_id::text, p1.field, p1.source_system, p1.value, p2.source_system, p2.value
		from entity_provenance p1
		join entity_provenance p2 on p1.entity_id = p2.entity_id and p1.field = p2.field
			and p1.value <> p2.value and p1.source_system < p2.source_system
		join entities e on e.id = p1.entity_id
		where e.scope_project = $1
		order by p1.entity_id, p1.field`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProvenanceConflict
	for rows.Next() {
		var c ProvenanceConflict
		if err := rows.Scan(&c.EntityID, &c.Field, &c.SourceA, &c.ValueA, &c.SourceB, &c.ValueB); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveCursor / LoadCursor 实现 connector 断点续传（按来源持久化）。
func (s *Store) SaveCursor(ctx context.Context, source, cursor string) error {
	_, err := s.pool.Exec(ctx, `
		insert into connector_cursors (source, cursor) values ($1, $2)
		on conflict (source) do update set cursor = excluded.cursor, updated_at = now()`, source, cursor)
	return err
}

func (s *Store) LoadCursor(ctx context.Context, source string) (string, bool, error) {
	var cursor string
	err := s.pool.QueryRow(ctx, `select cursor from connector_cursors where source = $1`, source).Scan(&cursor)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return cursor, true, nil
}

// ResolveIdentityConflict 记录人工裁决指针（不改写任何来源原值，冲突行保留可审计）。
func (s *Store) ResolveIdentityConflict(ctx context.Context, alias, userRef, actor, reason string) error {
	if strings.TrimSpace(alias) == "" || strings.TrimSpace(userRef) == "" || strings.TrimSpace(reason) == "" {
		return fmt.Errorf("alias, userRef and reason required")
	}
	ct, err := s.pool.Exec(ctx, `update identity_map set resolved_user_ref = $2 where alias = $1`, alias, userRef)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("no identity row for alias %q", alias)
	}
	payload, _ := json.Marshal(map[string]string{"alias": alias, "user_ref": userRef, "reason": reason})
	return s.AppendAuditEvent(ctx, actor, "identity_resolved", "", string(payload))
}

// SetGroupProjects 配置用户组→项目映射（ABAC 属性，审计留痕）。
func (s *Store) SetGroupProjects(ctx context.Context, grp string, projects []string, actor string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `delete from group_projects where grp = $1`, grp); err != nil {
		return err
	}
	for _, p := range projects {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `insert into group_projects (grp, project) values ($1, $2)`, grp, p); err != nil {
			return err
		}
	}
	if err := appendAudit(ctx, tx, actor, "set_group_projects", "",
		fmt.Sprintf(`{"group":%q,"projects":%d}`, grp, len(projects))); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ProjectsForGroups 返回这些组可补充可见的项目集合（去重排序）。
func (s *Store) ProjectsForGroups(ctx context.Context, groups []string) ([]string, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `select distinct project from group_projects where grp = any($1) order by project`, groups)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
