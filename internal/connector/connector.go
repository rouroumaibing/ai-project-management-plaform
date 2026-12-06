// Package connector 实现 M2：数据源 SPI、fixture 插件、健康状态机、ACL 默认拒绝、
// 身份归一、盲区与漂移检测。设计契约见 docs/design/modules/m2-connector.md。
package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// Record 是来源记录的规范化视图（SPI 消费的最小面）。
type Record struct {
	SourceRef    string         `json:"source_ref"`
	EntityType   string         `json:"entity_type"`
	Title        string         `json:"title"`
	Status       string         `json:"status"`
	OwnerAlias   string         `json:"owner_alias"` // 人名/别名，经 identity_map 归一为 user_ref
	ScopeProject string         `json:"scope_project"`
	Ext          map[string]any `json:"ext"`
}

// Source 是 connector SPI 四必答中的两问（拉取 / schema）；健康与 ACL 由 Syncer 统一承担。
type Source interface {
	Name() string
	DisplayName() string // source_system 展示名（实体 source_system 落此值）
	FetchAll(ctx context.Context) ([]Record, error)
	Fields() []string // 当前 schema（用于漂移检测）
}

// fixtureFile 是 fixture JSON 的磁盘形态。
type fixtureFile struct {
	SourceSystem string   `json:"source_system"`
	Records      []Record `json:"records"`
}

// FixtureSource 从 JSON 文件读记录（每次 FetchAll 重读文件 → 漂移与失败均可注入）。
// source_system 在构造期解析一次固定；此后文件损坏只影响 FetchAll，不影响健康键。
type FixtureSource struct {
	path   string
	system string
	fields []string
}

// NewFixtureSource 构造。文件可解析时取 source_system；否则回退为文件名（去扩展名）。
func NewFixtureSource(path string) *FixtureSource {
	f := &FixtureSource{path: path}
	if data, err := os.ReadFile(path); err == nil {
		var ff fixtureFile
		if json.Unmarshal(data, &ff) == nil && ff.SourceSystem != "" {
			f.system = ff.SourceSystem
		}
	}
	if f.system == "" {
		base := filepath.Base(path)
		f.system = strings.TrimSuffix(base, filepath.Ext(base))
	}
	return f
}

func (f *FixtureSource) Name() string { return f.system }

func (f *FixtureSource) DisplayName() string { return f.system }

func (f *FixtureSource) FetchAll(ctx context.Context) ([]Record, error) {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return nil, fmt.Errorf("read fixture: %w", err)
	}
	var ff fixtureFile
	if err := json.Unmarshal(data, &ff); err != nil {
		return nil, fmt.Errorf("parse fixture: %w", err)
	}
	for i := range ff.Records {
		if ff.Records[i].Ext == nil {
			ff.Records[i].Ext = map[string]any{}
		}
	}
	return ff.Records, nil
}

func (f *FixtureSource) Fields() []string {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return f.fields
	}
	var ff fixtureFile
	if json.Unmarshal(data, &ff) != nil {
		return f.fields
	}
	set := map[string]bool{}
	for _, r := range ff.Records {
		for k := range r.Ext {
			set[k] = true
		}
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// identitiesFile 是身份 fixture 的磁盘形态。
type identitiesFile struct {
	Identities []struct {
		Alias        string  `json:"alias"`
		UserRef      string  `json:"user_ref"`
		SourceSystem string  `json:"source_system"`
		Confidence   float64 `json:"confidence"`
		State        string  `json:"state"`
	} `json:"identities"`
}

// ---------- Syncer ----------

// 健康状态机（契约 §3）：normal →(连续失败)→ disconnected；恢复成功 → normal；
// stale 是查询时计算的派生态（last_sync 超阈值）。
const (
	HealthNormal       = "normal"
	HealthStale        = "stale"
	HealthDisconnected = "disconnected"
)

// Health 是单来源的健康状态。
type Health struct {
	State               string
	LastSync            time.Time
	ConsecutiveFailures int
	LastFailure         string
}

// Rejected 是一条被拒记录（拒绝必须带理由且可审计）。
type Rejected struct {
	SourceRef string `json:"source_ref"`
	Reason    string `json:"reason"`
}

// SyncSummary 是一次同步的结果。
type SyncSummary struct {
	Source   string     `json:"source"`
	Imported int        `json:"imported"`
	Rejected int        `json:"rejected"`
	Details  []Rejected `json:"details,omitempty"`
	Drift    []string   `json:"drift,omitempty"` // 与上次同步相比的 schema 变化
}

// Syncer 管理 N 个来源的同步（ACL/身份/健康/漂移统一在此层）。
type Syncer struct {
	store      *ledger.Store
	sources    []Source
	health     map[string]*Health
	schemas    map[string][]string
	staleAfter time.Duration
	now        func() time.Time           // 可注入时钟
	acl        map[string]map[string]bool // 来源自报 ACL（默认拒绝：缺失即不许可见）
}

// NewSyncer 构造；staleAfter 是盲区判定阈值（契约 §2 ⑦：connector 数据过期 → 盲区，不产生风险）。
func NewSyncer(store *ledger.Store, staleAfter time.Duration, sources ...Source) *Syncer {
	return &Syncer{
		store:      store,
		sources:    sources,
		health:     map[string]*Health{},
		schemas:    map[string][]string{},
		staleAfter: staleAfter,
		now:        time.Now,
		acl:        map[string]map[string]bool{},
	}
}

// SetClock 注入时钟（测试用）。
func (s *Syncer) SetClock(now func() time.Time) { s.now = now }

// LoadIdentities 从 fixture 文件装载身份映射（不裁决冲突：conflict 行原样入库）。
func (s *Syncer) LoadIdentities(ctx context.Context, actor, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read identities: %w", err)
	}
	var idf identitiesFile
	if err := json.Unmarshal(data, &idf); err != nil {
		return fmt.Errorf("parse identities: %w", err)
	}
	for _, id := range idf.Identities {
		if err := s.store.UpsertIdentity(ctx, id.Alias, id.UserRef, id.SourceSystem, id.Confidence, id.State); err != nil {
			return fmt.Errorf("upsert identity %s: %w", id.Alias, err)
		}
	}
	return nil
}

func (s *Syncer) healthFor(name string) *Health {
	if s.health[name] == nil {
		s.health[name] = &Health{State: HealthDisconnected, LastFailure: "never synced"}
	}
	return s.health[name]
}

// EffectiveState 返回查询时健康态：disconnected 固定；否则 last_sync 超阈值为 stale。
func (s *Syncer) EffectiveState(name string) string {
	h := s.healthFor(name)
	if h.State == HealthDisconnected {
		return HealthDisconnected
	}
	if s.now().Sub(h.LastSync) > s.staleAfter {
		return HealthStale
	}
	return HealthNormal
}

// ListBlindSpots 返回当前处于 stale/disconnected 的来源（盲区可见：看到的可能是残缺事实）。
func (s *Syncer) ListBlindSpots() []string {
	var out []string
	for _, src := range s.sources {
		if st := s.EffectiveState(src.DisplayName()); st != HealthNormal {
			out = append(out, fmt.Sprintf("%s:%s", src.DisplayName(), st))
		}
	}
	sort.Strings(out)
	return out
}

// SyncNow 同步单来源：fetch → 逐条 ACL/身份 → 幂等导入 + provenance。拒绝逐条带理由并审计。
func (s *Syncer) SyncNow(ctx context.Context, actor, displayName string) (*SyncSummary, error) {
	var src Source
	for _, cand := range s.sources {
		if cand.DisplayName() == displayName {
			src = cand
			break
		}
	}
	if src == nil {
		return nil, fmt.Errorf("unknown source %q", displayName)
	}
	h := s.healthFor(src.DisplayName())
	if full, ok := src.(FullSource); ok {
		if err := full.Health(ctx); err != nil {
			h.ConsecutiveFailures++
			h.LastFailure = err.Error()
			h.State = HealthDisconnected
			return nil, fmt.Errorf("health %s: %w", displayName, err)
		}
		projects, err := full.ACL(ctx)
		if err != nil {
			return nil, fmt.Errorf("acl %s: %w", displayName, err)
		}
		allowed := map[string]bool{}
		for _, p := range projects {
			allowed[p] = true
		}
		s.acl[displayName] = allowed
	}

	recs, err := src.FetchAll(ctx)
	if err != nil {
		h.ConsecutiveFailures++
		h.LastFailure = err.Error()
		h.State = HealthDisconnected
		return nil, fmt.Errorf("fetch %s: %w", displayName, err)
	}

	// 漂移检测（契约 §5）：与上次 schema 比，新增/移除字段
	drift := s.detectDrift(src.DisplayName(), src.Fields())
	h.ConsecutiveFailures = 0
	h.LastSync = s.now()
	h.State = HealthNormal

	sum := &SyncSummary{Source: displayName, Drift: drift}
	for _, rec := range recs {
		if reason := s.validate(displayName, rec); reason != "" {
			sum.Rejected++
			sum.Details = append(sum.Details, Rejected{SourceRef: rec.SourceRef, Reason: reason})
			payload, _ := json.Marshal(map[string]string{"source": displayName, "source_ref": rec.SourceRef, "reason": reason})
			_ = s.store.AppendAuditEvent(ctx, actor, "connector_reject", "", string(payload)) // 拒绝也必须可审计
			continue
		}
		owner, err := s.store.ResolveOwner(ctx, rec.OwnerAlias)
		if err != nil {
			reason := "identity_missing"
			if strings.Contains(err.Error(), "conflict") {
				reason = "identity_conflict"
			}
			sum.Rejected++
			sum.Details = append(sum.Details, Rejected{SourceRef: rec.SourceRef, Reason: reason})
			payload, _ := json.Marshal(map[string]string{"source": displayName, "source_ref": rec.SourceRef, "reason": reason, "alias": rec.OwnerAlias})
			_ = s.store.AppendAuditEvent(ctx, actor, "connector_reject", "", string(payload))
			continue
		}

		id, exists, err := s.store.FindBySource(ctx, displayName, rec.SourceRef)
		if err != nil {
			return sum, fmt.Errorf("find %s: %w", rec.SourceRef, err)
		}
		if exists {
			// 幂等：实体已存在，不重建；新值走 provenance 追加（原值保留，展示值另算）
			if err := s.appendProvenance(ctx, actor, id, displayName, rec); err != nil {
				return sum, err
			}
			sum.Imported++
			continue
		}
		newID, err := s.store.CreateEntity(ctx, "connector-"+displayName, ledger.Entity{
			Type: rec.EntityType, Title: rec.Title, Status: rec.Status, Trust: "confirmed",
			Owner: owner, ScopeProject: rec.ScopeProject,
			SourceSystem: displayName, SourceRef: rec.SourceRef, Ext: rec.Ext,
		})
		if err != nil {
			return sum, fmt.Errorf("create %s: %w", rec.SourceRef, err)
		}
		if err := s.appendProvenance(ctx, actor, newID, displayName, rec); err != nil {
			return sum, err
		}
		sum.Imported++
	}
	return sum, nil
}

// validate 是 ACL 检查（契约 §2 ③）：scope 无法映射 → 默认拒绝。
func (s *Syncer) validate(source string, rec Record) string {
	if strings.TrimSpace(rec.ScopeProject) == "" || rec.ScopeProject == "__unmapped__" {
		return "acl_denied"
	}
	if allowed, ok := s.acl[source]; ok && !allowed[rec.ScopeProject] {
		return "acl_denied"
	}
	return ""
}

func (s *Syncer) appendProvenance(ctx context.Context, actor, entityID, source string, rec Record) error {
	asOf := s.now()
	fields := map[string]string{"title": rec.Title, "status": rec.Status}
	for name := range fields {
		if err := s.store.AppendProvenance(ctx, actor, entityID, name, source, rec.SourceRef, fields[name], asOf); err != nil {
			return fmt.Errorf("provenance %s: %w", name, err)
		}
	}
	for _, k := range sortedKeys(rec.Ext) {
		v := fmt.Sprintf("%v", rec.Ext[k])
		if err := s.store.AppendProvenance(ctx, actor, entityID, k, source, rec.SourceRef, v, asOf); err != nil {
			return fmt.Errorf("provenance %s: %w", k, err)
		}
	}
	return nil
}

// detectDrift 比较当前 schema 与上次同步记录的 schema。
func (s *Syncer) detectDrift(name string, current []string) []string {
	var changes []string
	prev := map[string]bool{}
	for _, f := range s.schemas[name] {
		prev[f] = true
	}
	cur := map[string]bool{}
	for _, f := range current {
		cur[f] = true
		if !prev[f] && s.schemas[name] != nil {
			changes = append(changes, "added:"+f)
		}
	}
	for _, f := range s.schemas[name] {
		if !cur[f] {
			changes = append(changes, "removed:"+f)
		}
	}
	sort.Strings(changes)
	s.schemas[name] = current
	return changes
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
