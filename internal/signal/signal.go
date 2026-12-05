// Package signal 实现 M4 信号引擎：三类规则信号（contradiction/staleness/process_fact）为纯函数，
// signal 实体状态机与 triage（确认/驳回必附理由）。设计契约见 docs/design/modules/m4-signal-engine.md。
package signal

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

const (
	KindContradiction = "contradiction"
	KindStaleness     = "staleness"
	KindProcessFact   = "process_fact"
)

// signal 生命周期状态（信封 status 承载）。
const (
	SigNew       = "new"
	SigConfirmed = "confirmed"
	SigDismissed = "dismissed"
)

// DismissReasons 是驳回词表（design.md D1 子集，借鉴药物警戒「非信号附理由」）。
var DismissReasons = map[string]bool{
	"duplicate": true, "stale": true, "known": true, "not_a_risk": true, "other": true,
}

// ---------- 纯函数核心（可离线用合成 fixture 回放）----------

// Entity 是检测输入的裁剪视图。
type Entity struct {
	ID     string
	Title  string
	Status string
	Owner  string
	Source string
	Ext    map[string]any
}

// Pair 是跨来源匹配到的一对实体（同主题、不同来源）。
type Pair struct {
	A, B Entity
}

// NormalizeTitle 归一化标题（匹配键）。纯函数。
func NormalizeTitle(t string) string {
	return strings.ToLower(strings.Join(strings.Fields(t), ""))
}

// MatchPairs 按归一化标题跨来源配对。纯函数：同来源不与自身配对。
func MatchPairs(entities []Entity) []Pair {
	byTitle := map[string][]Entity{}
	for _, e := range entities {
		byTitle[NormalizeTitle(e.Title)] = append(byTitle[NormalizeTitle(e.Title)], e)
	}
	var out []Pair
	for _, group := range byTitle {
		if len(group) < 2 {
			continue
		}
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				if group[i].Source != group[j].Source {
					out = append(out, Pair{A: group[i], B: group[j]})
				}
			}
		}
	}
	// 稳定输出（决定论测试）
	sort.Slice(out, func(i, j int) bool { return out[i].A.ID < out[j].A.ID })
	return out
}

// Contradiction 是一对实体的一个字段冲突（两来源原值并陈）。
type Contradiction struct {
	Field  string
	ValueA string
	ValueB string
}

// DetectContradictions 比较一对实体的共有 ext 字段 + status，值不同即冲突。纯函数。
// （契约边界：v0 只比对结构化值，不做语义判断；单侧缺失不算矛盾——缺失走补齐建议 M1 B5。）
func DetectContradictions(p Pair) []Contradiction {
	var out []Contradiction
	if p.A.Status != p.B.Status {
		out = append(out, Contradiction{Field: "status", ValueA: p.A.Status, ValueB: p.B.Status})
	}
	fields := map[string]bool{}
	for k := range p.A.Ext {
		fields[k] = true
	}
	for k := range p.B.Ext {
		fields[k] = true
	}
	for _, f := range sortedKeys(fields) {
		va, aok := p.A.Ext[f]
		vb, bok := p.B.Ext[f]
		if !aok || !bok {
			continue
		}
		if fmt.Sprintf("%v", va) != fmt.Sprintf("%v", vb) {
			out = append(out, Contradiction{Field: f, ValueA: fmt.Sprintf("%v", va), ValueB: fmt.Sprintf("%v", vb)})
		}
	}
	return out
}

// Evidence 是矛盾的证据结构（结构化投影；自由文本不进通知层——M5 消费此结构）。
type Evidence struct {
	Field   string `json:"field"`
	SourceA string `json:"source_a"`
	ValueA  string `json:"value_a"`
	SourceB string `json:"source_b"`
	ValueB  string `json:"value_b"`
}

// Engine 是信号引擎。
type Engine struct {
	store *ledger.Store
	now   func() time.Time
}

// NewEngine 构造。
func NewEngine(store *ledger.Store) *Engine {
	return &Engine{store: store, now: time.Now}
}

// SetClock 注入时钟（测试用）。
func (e *Engine) SetClock(now func() time.Time) { e.now = now }

// Scan 对指定项目跑矛盾检测：配对 → 比对 → signal 落账本。
// 幂等：dedupe 键 = contra:<project>:<title>:<field>；已存在的同键信号同样计入返回。
// 返回本次检测到的 signal id 列表（新建或既有）。
func (e *Engine) Scan(ctx context.Context, actor, project string) ([]string, error) {
	rows, err := e.store.QueryEntities(ctx, ledger.EntityFilter{Project: project})
	if err != nil {
		return nil, fmt.Errorf("scan query: %w", err)
	}
	var entities []Entity
	for _, r := range rows {
		if r.Type == "signal" {
			continue // 信号不参与配对
		}
		entities = append(entities, Entity{
			ID: r.ID, Title: r.Title, Status: r.Status, Owner: r.Owner, Source: r.SourceSystem, Ext: r.Ext,
		})
	}
	var ids []string
	for _, p := range MatchPairs(entities) {
		for _, c := range DetectContradictions(p) {
			dedupe := fmt.Sprintf("contra:%s:%s:%s", project, NormalizeTitle(p.A.Title), c.Field)
			if id, found, _ := e.store.FindBySource(ctx, "signal-engine", dedupe); found {
				ids = append(ids, id) // 幂等：已存在的同键信号也计入检测结果
				continue
			}
			ev := []Evidence{{Field: c.Field, SourceA: p.A.Source, ValueA: c.ValueA, SourceB: p.B.Source, ValueB: c.ValueB}}
			sig := ledger.Entity{
				Type: "signal", Title: fmt.Sprintf("矛盾：%s.%s", NormalizeTitle(p.A.Title), c.Field),
				Status: SigNew, Trust: "confirmed",
				Owner: p.A.Owner, ScopeProject: project,
				SourceSystem: "signal-engine", SourceRef: dedupe,
				Ext: map[string]any{
					"kind": KindContradiction, "subject_refs": []string{p.A.ID, p.B.ID},
					"evidence": ev,
				},
			}
			id, err := e.store.CreateEntity(ctx, actor, sig)
			if err != nil {
				return ids, fmt.Errorf("create signal: %w", err)
			}
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// ErrInvalidTransition 信号状态机非法迁移。
var ErrInvalidTransition = fmt.Errorf("invalid signal transition")

// ConfirmSignal 分诊确认：生成 risk/issue 并双向挂链（signal.ext.confirmed_as ↔ risk.ext.origin_signal）。
// 幂等：已确认的信号返回既有 risk id。
func (e *Engine) ConfirmSignal(ctx context.Context, actor, signalID, asType string) (string, error) {
	if asType != "risk" && asType != "issue" {
		return "", fmt.Errorf("confirm target must be risk or issue, got %q", asType)
	}
	sig, err := e.loadSignal(ctx, signalID)
	if err != nil {
		return "", err
	}
	if existing, ok := sig.Ext["confirmed_as"]; ok {
		return fmt.Sprintf("%v", existing), nil // 幂等
	}
	if sig.Status == SigDismissed {
		return "", fmt.Errorf("%w: dismissed signal cannot be confirmed", ErrInvalidTransition)
	}

	evid, _ := json.Marshal(sig.Ext["evidence"])
	risk := ledger.Entity{
		Type: asType, Title: sig.Title, Status: "open", Trust: "confirmed",
		Owner: sig.Owner, ScopeProject: sig.ScopeProject,
		SourceSystem: "signal-engine", SourceRef: "confirmed:" + sig.SourceRef,
		Ext: map[string]any{"origin_signal": sig.ID, "evidence": json.RawMessage(evid)},
	}
	riskID, err := e.store.CreateEntity(ctx, actor, risk)
	if err != nil {
		return "", fmt.Errorf("create confirmed risk: %w", err)
	}
	// 双向挂链：signal ext.confirmed_as + status→confirmed
	if err := e.setSignalExt(ctx, actor, sig, map[string]any{"confirmed_as": riskID}, SigConfirmed); err != nil {
		return "", err
	}
	return riskID, nil
}

// DismissSignal 驳回：必须附词表理由；other 必附文本。
func (e *Engine) DismissSignal(ctx context.Context, actor, signalID, reason, note string) error {
	if !DismissReasons[reason] {
		return fmt.Errorf("dismiss reason %q not in wordlist %v", reason, wordlist())
	}
	if reason == "other" && strings.TrimSpace(note) == "" {
		return fmt.Errorf("dismiss reason 'other' requires note")
	}
	sig, err := e.loadSignal(ctx, signalID)
	if err != nil {
		return err
	}
	if sig.Status == SigConfirmed {
		return fmt.Errorf("%w: confirmed signal cannot be dismissed", ErrInvalidTransition)
	}
	return e.setSignalExt(ctx, actor, sig, map[string]any{
		"dismiss_reason": reason, "dismiss_note": note,
	}, SigDismissed)
}

// loadSignal 按-id 加载 signal 实体行。
func (e *Engine) loadSignal(ctx context.Context, signalID string) (*ledger.EntityRow, error) {
	sigs, err := e.store.QueryEntities(ctx, ledger.EntityFilter{Type: "signal"})
	if err != nil {
		return nil, fmt.Errorf("load signal: %w", err)
	}
	for i := range sigs {
		if sigs[i].ID == signalID {
			return &sigs[i], nil
		}
	}
	return nil, ledger.ErrNotFound
}

// setSignalExt 更新 signal 的 ext 与 status，并追加分诊审计。
func (e *Engine) setSignalExt(ctx context.Context, actor string, sig *ledger.EntityRow, ext map[string]any, newStatus string) error {
	merged := map[string]any{}
	for k, v := range sig.Ext {
		merged[k] = v
	}
	for k, v := range ext {
		merged[k] = v
	}
	tx, err := e.store.Pool().Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	b, _ := json.Marshal(merged)
	if _, err := tx.Exec(ctx, "update entities set ext = $2, status = $3, updated_at = now() where id = $1", sig.ID, string(b), newStatus); err != nil {
		return fmt.Errorf("update signal: %w", err)
	}
	payload, _ := json.Marshal(map[string]string{"signal": sig.ID, "to": newStatus})
	action := "signal_confirm"
	if newStatus == SigDismissed {
		action = "signal_dismiss"
	}
	if _, err := tx.Exec(ctx, `
		with prev as (
			select coalesce((select row_hash from audit_chain order by seq desc limit 1), '\x00'::bytea) as p
		)
		insert into audit_chain (actor, action, entity_id, payload, prev_hash, row_hash)
		select $1, $2, $3::uuid, $4::jsonb, prev.p,
		       digest(prev.p::text || $1 || $2 || $4::jsonb::text, 'sha256')
		from prev`, actor, action, sig.ID, string(payload)); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return tx.Commit(ctx)
}

// DetectStaleness 把盲区转成 staleness 信号（幂等键 staleness:<source:state>）。
// 盲区不产生风险（design.md C4），只产生「数据可能残缺」的信号。
func (e *Engine) DetectStaleness(ctx context.Context, actor, project string, blindSpots []string) ([]string, error) {
	var created []string
	for _, spot := range blindSpots {
		dedupe := "staleness:" + project + ":" + spot
		if _, found, _ := e.store.FindBySource(ctx, "signal-engine", dedupe); found {
			continue
		}
		sig := ledger.Entity{
			Type: "signal", Title: "数据陈旧：" + spot, Status: SigNew, Trust: "confirmed",
			Owner: e.projectOwner(ctx, project), ScopeProject: project,
			SourceSystem: "signal-engine", SourceRef: dedupe,
			Ext: map[string]any{"kind": KindStaleness, "subject_refs": []string{}, "evidence": []Evidence{}},
		}
		id, err := e.store.CreateEntity(ctx, actor, sig)
		if err != nil {
			return created, err
		}
		created = append(created, id)
	}
	return created, nil
}

// DetectProcessFacts 检出过程事实信号：同字段出现过多来源多值（如 target_date 改 ≥2 次）。
// 期望值来源：契约 §2 process_fact（截止日被改 ≥2 次、到期前无进展）。
func (e *Engine) DetectProcessFacts(ctx context.Context, actor, project string) ([]string, error) {
	rows, err := e.store.QueryEntities(ctx, ledger.EntityFilter{Project: project})
	if err != nil {
		return nil, err
	}
	var created []string
	for _, r := range rows {
		if r.Type == "signal" {
			continue
		}
		for _, field := range []string{"target_date", "status"} {
			prov, err := e.store.ProvenanceFor(ctx, r.ID, field)
			if err != nil {
				return created, err
			}
			values := map[string]bool{}
			for _, p := range prov {
				values[p.Value] = true
			}
			if len(values) < 2 {
				continue
			}
			dedupe := fmt.Sprintf("process:%s:%s", r.ID, field)
			if _, found, _ := e.store.FindBySource(ctx, "signal-engine", dedupe); found {
				continue
			}
			sig := ledger.Entity{
				Type: "signal", Title: fmt.Sprintf("过程事实：%s 的 %s 已变更 %d 次", r.Title, field, len(values)),
				Status: SigNew, Trust: "confirmed", Owner: r.Owner, ScopeProject: project,
				SourceSystem: "signal-engine", SourceRef: dedupe,
				Ext: map[string]any{"kind": KindProcessFact, "subject_refs": []string{r.ID}, "evidence": []Evidence{}},
			}
			id, err := e.store.CreateEntity(ctx, actor, sig)
			if err != nil {
				return created, err
			}
			created = append(created, id)
		}
	}
	return created, nil
}

func (e *Engine) projectOwner(ctx context.Context, project string) string {
	rows, _ := e.store.QueryEntities(ctx, ledger.EntityFilter{Project: project})
	for _, r := range rows {
		if r.Owner != "" {
			return r.Owner
		}
	}
	return "unassigned"
}

func wordlist() []string {
	var out []string
	for k := range DismissReasons {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
