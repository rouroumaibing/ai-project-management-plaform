// Package action 实现 M5 动作层：期望状态规则评估、偏差对象状态机、影子触达、L1-L3 可补救性判定。
// 设计契约见 docs/design/modules/m5-action-layer.md。硬约束：触达 schema 无自由文本字段；
// 影子模式下零真实发送；MCP 来源写操作默认受污染（L3）。
package action

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

//go:embed migrations/001_action.sql
var migrationSQL string

//go:embed migrations/011_action_full.sql
var fullMigrationSQL string

// Store 封装动作层存储（复用账本连接池）。
type Store struct {
	pool *pgxpool.Pool
}

// Migrate 经账本统一版本表执行动作层建表（版本 10，与 ledger 共用 advisory lock(722)）。
func (s *Store) Migrate(ctx context.Context) error {
	if err := ledger.ApplyMigration(ctx, s.pool, 10, migrationSQL); err != nil {
		return err
	}
	return ledger.ApplyMigration(ctx, s.pool, 11, fullMigrationSQL)
}

// NewStore 构造（pool 由账本层共享：ledgerStore.Pool()）。
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// ---------- 期望状态规则（声明式，口径可审计）----------

// Rule 是期望状态规则：EntityType 的实体若 ext 缺少 Required 字段（且 severity 命中 SeverityOfInterest）即偏差。
type Rule struct {
	ID                 string   `json:"id"`
	EntityType         string   `json:"entity_type"`
	RequiredExtFields  []string `json:"required_ext_fields"`
	SeverityOfInterest []string `json:"severity_of_interest,omitempty"` // 空 = 全部 severity
	Description        string   `json:"description"`
}

// violated 判断实体是否违反规则（纯函数）。
func (r Rule) violated(status string, ext map[string]any) (bool, string) {
	if r.EntityType != "risk" && r.EntityType != "issue" && r.EntityType != "task" && r.EntityType != "requirement" && r.EntityType != "initiative" {
		return false, ""
	}
	if len(r.SeverityOfInterest) > 0 {
		sev := ledger.SeverityOf(ext)
		if !containsStr(r.SeverityOfInterest, sev) {
			return false, ""
		}
	}
	for _, f := range r.RequiredExtFields {
		if v, ok := ext[f]; !ok || fmt.Sprintf("%v", v) == "" {
			return true, fmt.Sprintf("missing_ext:%s", f)
		}
	}
	return false, ""
}

func containsStr(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// DefaultRules 是 v0 规则集（A1 用例来源：契约 §2 ②）。
var DefaultRules = []Rule{
	{ID: "s0s1_needs_mitigation", EntityType: "risk", RequiredExtFields: []string{"mitigation"}, SeverityOfInterest: []string{"S0", "S1"}, Description: "高/严重风险必须有缓解措施"},
}

// ---------- 偏差对象状态机（契约 §3：open/acknowledged/snoozed/resolved/stale，resolved 不复活）----------

var transitions = map[string][]string{
	"open":         {"acknowledged", "snoozed", "resolved"},
	"acknowledged": {"snoozed", "resolved"},
	"snoozed":      {"acknowledged", "resolved"},
	"stale":        {"acknowledged", "resolved"}, // stale 冻结期间仅允许人工解除
	"resolved":     {},                           // 不复活
}

// ErrInvalidTransition 非法状态迁移。
var ErrInvalidTransition = fmt.Errorf("invalid deviation transition")

// Deviation 是偏差对象行。
type Deviation struct {
	ID           int64          `json:"id"`
	RuleID       string         `json:"rule_id"`
	EntityID     string         `json:"entity_id"`
	ScopeProject string         `json:"scope_project"`
	Owner        string         `json:"owner"`
	State        string         `json:"state"`
	Detail       map[string]any `json:"detail"`
}

// KV 是触达投影的最小单元（结构化键值；类型层排除自由文本——正文不进通知）。
type KV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Touchpoint 是一条触达记录（v0 全部 shadow=true，零真实发送）。
type Touchpoint struct {
	ID           int64     `json:"id"`
	DeviationID  int64     `json:"deviation_id"`
	Recipient    string    `json:"recipient"`
	Level        string    `json:"level"`
	Contaminated bool      `json:"contaminated"`
	Shadow       bool      `json:"shadow"`
	Projection   []KV      `json:"projection"`
	CreatedAt    time.Time `json:"created_at"`
}

// ---------- 引擎 ----------

// Engine 是动作层引擎。
type Engine struct {
	store  *Store
	ledger *ledger.Store
	rules  []Rule
}

// NewEngine 构造。
func NewEngine(store *Store, ledgerStore *ledger.Store, rules []Rule) *Engine {
	if rules == nil {
		rules = DefaultRules
	}
	return &Engine{store: store, ledger: ledgerStore, rules: rules}
}

// EvaluateRules 对项目跑规则评估：违反 → 偏差对象（幂等：同 rule+entity 不重复建立）。
// 返回 (新建数, 当前 open 总数)。
func (e *Engine) EvaluateRules(ctx context.Context, actor, project string) (int, int, error) {
	rows, err := e.ledger.QueryEntities(ctx, ledger.EntityFilter{Project: project})
	if err != nil {
		return 0, 0, fmt.Errorf("evaluate query: %w", err)
	}
	created := 0
	for _, r := range rows {
		if r.Type == "signal" {
			continue
		}
		for _, rule := range e.rules {
			if rule.EntityType != r.Type {
				continue
			}
			bad, detail := rule.violated(r.Status, r.Ext)
			if !bad {
				continue
			}
			ct, err := e.store.pool.Exec(ctx, `
				insert into action_deviations (rule_id, entity_id, scope_project, owner, state, detail)
				values ($1, $2, $3, $4, 'open', $5::jsonb)
				on conflict (rule_id, entity_id) do nothing`,
				rule.ID, r.ID, project, r.Owner, mustJSON(map[string]string{"detail": detail}))
			if err != nil {
				return created, 0, fmt.Errorf("upsert deviation: %w", err)
			}
			created += int(ct.RowsAffected())
		}
	}
	var openTotal int
	if err := e.store.pool.QueryRow(ctx,
		"select count(*) from action_deviations where scope_project = $1 and state = 'open'", project).Scan(&openTotal); err != nil {
		return created, 0, err
	}
	return created, openTotal, nil
}

// Transition 偏差状态迁移（resolved 不复活；非法迁移显式拒绝）。
func (e *Engine) Transition(ctx context.Context, actor string, devID int64, to string) error {
	var cur string
	err := e.store.pool.QueryRow(ctx,
		"select state from action_deviations where id = $1", devID).Scan(&cur)
	if err != nil {
		return fmt.Errorf("load deviation: %w", err)
	}
	if !containsStr(transitions[cur], to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, cur, to)
	}
	if _, err := e.store.pool.Exec(ctx,
		"update action_deviations set state = $2, updated_at = now() where id = $1", devID, to); err != nil {
		return fmt.Errorf("transition: %w", err)
	}
	return nil
}

// ClassifyLevel 可补救性分层（契约 §3 / C2）：MCP 来源 → L3 + 受污染（不可降级，无参数可绕过）；
// 其余单收件人结构化内部提醒 → L1。
func ClassifyLevel(source string) (level string, contaminated bool) {
	// 规范化大小写/空白：受污染输入不得借 " MCP " 之类伪装降级为 L1。
	if strings.EqualFold(strings.TrimSpace(source), "mcp") {
		return "L3", true
	}
	return "L1", false
}

// DispatchShadow 对项目的 open 偏差生成影子触达记录。
// 影子模式（契约 取舍4）：只记录「本会触达谁、说什么」，零真实发送。
// 投影只含结构化 KV（规则/实体/severity/期限），不含 title 等来源自由文本。
func (e *Engine) DispatchShadow(ctx context.Context, actor, project, source string) ([]Touchpoint, error) {
	level, contaminated := ClassifyLevel(source)
	rows, err := e.store.pool.Query(ctx, `
		select id, rule_id, entity_id, owner, detail from action_deviations
		where scope_project = $1 and state = 'open' order by id`, project)
	if err != nil {
		return nil, fmt.Errorf("load deviations: %w", err)
	}
	defer rows.Close()
	var out []Touchpoint
	now := time.Now()
	for rows.Next() {
		var devID int64
		var ruleID, entityID, owner string
		var detailJSON []byte
		if err := rows.Scan(&devID, &ruleID, &entityID, &owner, &detailJSON); err != nil {
			return out, fmt.Errorf("scan deviation: %w", err)
		}
		tp := Touchpoint{DeviationID: devID, Recipient: owner}
		tp.Level = level
		tp.Contaminated = contaminated
		tp.Shadow = true // 影子开关：硬约束，任何路径都不可置 false（v0 无真实发送通道）
		tp.Projection = []KV{
			{Key: "rule_id", Value: ruleID},
			{Key: "entity_id", Value: entityID},
		}
		var detail map[string]any
		_ = json.Unmarshal(detailJSON, &detail)
		for k, v := range detail {
			tp.Projection = append(tp.Projection, KV{Key: k, Value: fmt.Sprintf("%v", v)})
		}
		tp.CreatedAt = now
		if err := e.insertTouchpoint(ctx, &tp); err != nil {
			return out, err
		}
		out = append(out, tp)
	}
	return out, rows.Err()
}

// insertTouchpoint 追加触达记录。
func (e *Engine) insertTouchpoint(ctx context.Context, tp *Touchpoint) error {
	proj, _ := json.Marshal(tp.Projection)
	return e.store.pool.QueryRow(ctx, `
		insert into action_touchpoints (deviation_id, recipient, level, contaminated, shadow, projection)
		values ($1, $2, $3, $4, $5, $6::jsonb)
		returning id`,
		tp.DeviationID, tp.Recipient, tp.Level, tp.Contaminated, tp.Shadow, string(proj)).Scan(&tp.ID)
}

// ListTouchpoints 返回项目最近的触达记录（影子记录是可观测面）。
func (e *Engine) ListTouchpoints(ctx context.Context, project string, limit int) ([]Touchpoint, error) {
	rows, err := e.store.pool.Query(ctx, `
		select t.id, t.deviation_id, t.recipient, t.level, t.contaminated, t.shadow, t.projection, t.created_at
		from action_touchpoints t
		join action_deviations d on d.id = t.deviation_id
		where d.scope_project = $1
		order by t.id desc limit $2`, project, limit)
	if err != nil {
		return nil, fmt.Errorf("list touchpoints: %w", err)
	}
	defer rows.Close()
	var out []Touchpoint
	for rows.Next() {
		var tp Touchpoint
		var proj []byte
		if err := rows.Scan(&tp.ID, &tp.DeviationID, &tp.Recipient, &tp.Level, &tp.Contaminated, &tp.Shadow, &proj, &tp.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		_ = json.Unmarshal(proj, &tp.Projection)
		out = append(out, tp)
	}
	return out, rows.Err()
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
