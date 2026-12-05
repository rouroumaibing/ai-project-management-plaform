package ledger

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// 期1 扩展 API 用例（期望值来源：exploration-m0.md 差异表处置 + m2 契约 §2 ④）。

// E-P1 provenance 追加写 + 多来源并存：同字段两个来源各带 as-of。
func TestProvenance_AppendAndList(t *testing.T) {
	ctx := context.Background()
	e, _ := sampleEntity("p1")
	id, err := store.CreateEntity(ctx, "tester", e)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t0 := time.Now().Add(-48 * time.Hour)
	t1 := time.Now().Add(-24 * time.Hour)
	if err := store.AppendProvenance(ctx, "conn-tracker", id, "target_date", "tracker", "REQ-101", "2026-12-20", t0); err != nil {
		t.Fatalf("append tracker: %v", err)
	}
	if err := store.AppendProvenance(ctx, "conn-sheet", id, "target_date", "sheet", "ROW-12", "2027-01-15", t1); err != nil {
		t.Fatalf("append sheet: %v", err)
	}
	prov, err := store.ProvenanceFor(ctx, id, "target_date")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(prov) != 2 {
		t.Fatalf("provenance rows = %d, want 2", len(prov))
	}
	bySource := map[string]string{}
	for _, p := range prov {
		bySource[p.SourceSystem] = p.Value
	}
	if bySource["tracker"] != "2026-12-20" || bySource["sheet"] != "2027-01-15" {
		t.Fatalf("multi-source values wrong: %v", bySource)
	}

	// WORM 纪律：应用角色不可 UPDATE/DELETE（002 REVOKE，期望值来源：001 探针 P2 同型行为）
	appPool, err := Open(ctx, cfg.AppDSN)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	defer appPool.Close()
	for _, stmt := range []string{
		"update entity_provenance set value = 'x' where id = 1",
		"delete from entity_provenance where id = 1",
	} {
		if _, err := appPool.pool.Exec(ctx, stmt); err == nil {
			t.Fatalf("app role must be denied on entity_provenance: %s", stmt)
		}
	}
}

// E-Q1 QueryEntities 过滤语义：project/type/owner 三维过滤。
func TestQueryEntities_Filters(t *testing.T) {
	ctx := context.Background()
	e, suffix := sampleEntity("q1")
	e.Ext = map[string]any{"severity": "S0"}
	id, err := store.CreateEntity(ctx, "tester", e)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// 全部条件命中自身
	rows, err := store.QueryEntities(ctx, EntityFilter{Project: e.ScopeProject, Type: "risk"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.ID == id {
			found = true
			if r.Ext["severity"] != "S0" {
				t.Fatalf("ext severity = %v, want S0", r.Ext["severity"])
			}
		}
	}
	if !found {
		t.Fatalf("entity %s not found in project query (%d rows)", id, len(rows))
	}
	// type 过滤排除
	rows, err = store.QueryEntities(ctx, EntityFilter{Project: e.ScopeProject, Type: "task"})
	if err != nil {
		t.Fatalf("query task: %v", err)
	}
	for _, r := range rows {
		if r.ID == id {
			t.Fatal("risk must not appear under type=task filter")
		}
	}
	_ = suffix
}

// E-I1 身份映射：confirmed 归一；conflict 保留不裁决（返回冲突错误而非任选一个）。
func TestIdentity_ResolveAndConflict(t *testing.T) {
	ctx := context.Background()
	alias := fmt.Sprintf("alice-%d", time.Now().UnixNano())
	if err := store.UpsertIdentity(ctx, alias, "u-alice", "tracker", 1.0, "confirmed"); err != nil {
		t.Fatalf("upsert 1: %v", err)
	}
	if err := store.UpsertIdentity(ctx, alias, "u-alice", "sheet", 1.0, "confirmed"); err != nil {
		t.Fatalf("upsert 2: %v", err)
	}
	got, err := store.ResolveOwner(ctx, alias)
	if err != nil {
		t.Fatalf("resolve confirmed: %v", err)
	}
	if got != "u-alice" {
		t.Fatalf("owner = %q, want u-alice", got)
	}

	// 同 alias 另一来源给出不同 user_ref 且标 conflict → 拒绝归一
	conflicted := alias + "-c"
	if err := store.UpsertIdentity(ctx, conflicted, "u-chen", "sheet", 1.0, "confirmed"); err != nil {
		t.Fatalf("upsert c1: %v", err)
	}
	if err := store.UpsertIdentity(ctx, conflicted, "u-chen-alt", "tracker", 0.3, "conflict"); err != nil {
		t.Fatalf("upsert c2: %v", err)
	}
	if _, err := store.ResolveOwner(ctx, conflicted); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("want ErrIdentityConflict, got: %v", err)
	}
	// 缺失映射
	if _, err := store.ResolveOwner(ctx, alias+"-none"); !errors.Is(err, ErrIdentityMissing) {
		t.Fatalf("want ErrIdentityMissing, got: %v", err)
	}
}

// E-X1 signal 实体：entity_type=signal 可经信封写入（kind/subject_refs/evidence 在 ext）。
func TestSignalEntity_ExtPersistence(t *testing.T) {
	ctx := context.Background()
	suffix := fmt.Sprintf("sig-%d", time.Now().UnixNano())
	e := Entity{
		Type: "signal", Title: "contradiction:" + suffix, Status: "new", Trust: "confirmed",
		Owner: "owner-" + suffix, ScopeProject: "proj-" + suffix, SourceSystem: "signal-engine", SourceRef: "sig-" + suffix,
		Ext: map[string]any{
			"kind":         "contradiction",
			"subject_refs": []string{"00000000-0000-0000-0000-000000000000"},
			"evidence":     []map[string]string{{"source_a": "tracker", "value_a": "2026-12-20", "source_b": "sheet", "value_b": "2027-01-15"}},
		},
	}
	id, err := store.CreateEntity(ctx, "signal-engine", e)
	if err != nil {
		t.Fatalf("create signal: %v", err)
	}
	rows, err := store.QueryEntities(ctx, EntityFilter{Type: "signal", Project: e.ScopeProject})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != id || rows[0].Ext["kind"] != "contradiction" {
		t.Fatalf("signal ext roundtrip failed: %+v", rows)
	}
}
