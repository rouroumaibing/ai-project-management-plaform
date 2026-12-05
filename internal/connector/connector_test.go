package connector

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// E-C1..C6（期望值来源：m2-connector.md 契约 §2/§3/§5 + exploration-m0.md）。
// 复用仓库 fixture（fixtures/project-alpha）；漂移/失败注入用临时文件，不污染仓库数据。

func repoFixture(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs("../../fixtures/project-alpha/" + name)
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	return abs
}

func newTestSyncer(t *testing.T, store *ledger.Store, staleAfter time.Duration, sources ...Source) *Syncer {
	t.Helper()
	return NewSyncer(store, staleAfter, sources...)
}

// C1/C2/C3：双来源同步、ACL 默认拒绝、身份归一、幂等、provenance。
func TestSync_ImportsAclIdentityIdempotent(t *testing.T) {
	ctx := context.Background()
	tracker := NewFixtureSource(repoFixture(t, "tracker.json"))
	sheet := NewFixtureSource(repoFixture(t, "sheet.json"))
	sy := newTestSyncer(t, store, time.Hour, tracker, sheet)

	if err := sy.LoadIdentities(ctx, "test", repoFixture(t, "identities.json")); err != nil {
		t.Fatalf("load identities: %v", err)
	}

	st, err := sy.SyncNow(ctx, "test", "tracker")
	if err != nil {
		t.Fatalf("sync tracker: %v", err)
	}
	if st.Imported != 4 || st.Rejected != 0 {
		t.Fatalf("tracker summary = %+v, want imported=4 rejected=0", st)
	}

	sh, err := sy.SyncNow(ctx, "test", "sheet")
	if err != nil {
		t.Fatalf("sync sheet: %v", err)
	}
	if sh.Imported != 3 || sh.Rejected != 2 {
		t.Fatalf("sheet summary = %+v, want imported=3 rejected=2", sh)
	}
	reasons := map[string]string{}
	for _, d := range sh.Details {
		reasons[d.SourceRef] = d.Reason
	}
	// C2：scope 无法映射 → ACL 默认拒绝
	if reasons["ROW-15"] != "acl_denied" {
		t.Fatalf("ROW-15 reason = %q, want acl_denied", reasons["ROW-15"])
	}
	// C3：身份冲突保留不裁决 → 拒绝而非任选
	if reasons["ROW-16"] != "identity_conflict" {
		t.Fatalf("ROW-16 reason = %q, want identity_conflict", reasons["ROW-16"])
	}
	// 拒绝可审计
	var auditN int
	if err := store.Pool().QueryRow(ctx,
		"select count(*) from audit_chain where action = 'connector_reject' and payload->>'source_ref' = 'ROW-15'").Scan(&auditN); err != nil {
		t.Fatalf("audit query: %v", err)
	}
	if auditN < 1 {
		t.Fatal("acl rejection must be audited")
	}

	// C3：张三 → u-zhangsan 归一
	rows, err := store.QueryEntities(ctx, ledger.EntityFilter{Project: "project-alpha", Type: "requirement"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	ownerOK := false
	for _, r := range rows {
		if r.SourceRef == "REQ-101" {
			ownerOK = r.Owner == "u-zhangsan"
		}
	}
	if !ownerOK {
		t.Fatal("REQ-101 owner must be normalized to u-zhangsan")
	}

	// provenance：多来源原值并存（矛盾信号的数据前提）
	id, found, err := store.FindBySource(ctx, "tracker", "REQ-101")
	if err != nil || !found {
		t.Fatalf("find REQ-101: %v found=%v", err, found)
	}
	prov, err := store.ProvenanceFor(ctx, id, "target_date")
	if err != nil {
		t.Fatalf("provenance: %v", err)
	}
	if len(prov) < 1 || prov[0].Value != "2026-12-20" {
		t.Fatalf("tracker target_date provenance wrong: %+v", prov)
	}

	// 幂等：重复同步不产生重复实体
	sum, err := sy.SyncNow(ctx, "test", "tracker")
	if err != nil {
		t.Fatalf("resync: %v", err)
	}
	if sum.Imported != 4 {
		t.Fatalf("resync imported = %d, want 4 (idempotent update path)", sum.Imported)
	}
	entities, err := store.QueryEntities(ctx, ledger.EntityFilter{Project: "project-alpha"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	counts := map[string]int{}
	for _, r := range entities {
		counts[r.SourceSystem]++
	}
	if counts["tracker"] != 4 {
		t.Fatalf("tracker entities = %d, want 4 (no duplicates)", counts["tracker"])
	}
}

// C4：健康状态机——fetch 失败 → disconnected；恢复 → normal。
func TestHealth_DisconnectAndRecover(t *testing.T) {
	ctx := context.Background()
	tmp := filepath.Join(t.TempDir(), "flaky.json")
	src := NewFixtureSource(tmp)
	sy := newTestSyncer(t, store, time.Hour, src)

	// 初始（从未同步）：disconnected
	if got := sy.EffectiveState("flaky"); got != HealthDisconnected {
		t.Fatalf("initial state = %s, want disconnected", got)
	}
	// 写入合法 fixture → normal
	if err := os.WriteFile(tmp, []byte(`{"source_system":"flaky","records":[{"source_ref":"F-1","entity_type":"task","title":"t","status":"open","owner_alias":"张三","scope_project":"project-alpha","ext":{}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sy.LoadIdentities(ctx, "test", repoFixture(t, "identities.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := sy.SyncNow(ctx, "test", "flaky"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := sy.EffectiveState("flaky"); got != HealthNormal {
		t.Fatalf("state after sync = %s, want normal", got)
	}
	// 文件损坏 → fetch 失败 → disconnected
	if err := os.WriteFile(tmp, []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sy.SyncNow(ctx, "test", "flaky"); err == nil {
		t.Fatal("want fetch error for corrupt fixture")
	}
	if got := sy.EffectiveState("flaky"); got != HealthDisconnected {
		t.Fatalf("state after failure = %s, want disconnected", got)
	}
}

// C5：盲区——last_sync 超阈值 → 盲区命中；重新同步 → 消除。
func TestBlindSpots_StaleAndClear(t *testing.T) {
	ctx := context.Background()
	tmp := filepath.Join(t.TempDir(), "stale.json")
	if err := os.WriteFile(tmp, []byte(`{"source_system":"stale-src","records":[{"source_ref":"S-1","entity_type":"task","title":"t","status":"open","owner_alias":"张三","scope_project":"project-alpha","ext":{}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	src := NewFixtureSource(tmp)
	sy := newTestSyncer(t, store, time.Hour, src)
	if err := sy.LoadIdentities(ctx, "test", repoFixture(t, "identities.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := sy.SyncNow(ctx, "test", "stale-src"); err != nil {
		t.Fatal(err)
	}
	base := time.Now()
	// 时钟前进 2h（阈值 1h）→ stale 盲区
	sy.SetClock(func() time.Time { return base.Add(2 * time.Hour) })
	blinds := sy.ListBlindSpots()
	hit := false
	for _, b := range blinds {
		if b == "stale-src:stale" {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("blind spots = %v, want stale-src:stale", blinds)
	}
	// 重新同步（时钟在阈值内）→ 盲区消除
	sy.SetClock(func() time.Time { return base.Add(2 * time.Hour).Add(30 * time.Minute) })
	if _, err := sy.SyncNow(ctx, "test", "stale-src"); err != nil {
		t.Fatal(err)
	}
	for _, b := range sy.ListBlindSpots() {
		if b == "stale-src:stale" {
			t.Fatal("blind spot must clear after resync")
		}
	}
}

// C6：漂移检测——fixture 增/删 ext 字段被检出。
func TestSchemaDrift_Detected(t *testing.T) {
	ctx := context.Background()
	tmp := filepath.Join(t.TempDir(), "drift.json")
	v1 := `{"source_system":"drift-src","records":[{"source_ref":"D-1","entity_type":"task","title":"t","status":"open","owner_alias":"张三","scope_project":"project-alpha","ext":{"target_date":"2026-12-01"}}]}`
	v2 := `{"source_system":"drift-src","records":[{"source_ref":"D-1","entity_type":"task","title":"t","status":"open","owner_alias":"张三","scope_project":"project-alpha","ext":{"target_date":"2026-12-01","priority":"P1"}}]}`
	if err := os.WriteFile(tmp, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	src := NewFixtureSource(tmp)
	sy := newTestSyncer(t, store, time.Hour, src)
	if err := sy.LoadIdentities(ctx, "test", repoFixture(t, "identities.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := sy.SyncNow(ctx, "test", "drift-src"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := sy.SyncNow(ctx, "test", "drift-src")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range sum.Drift {
		if d == "added:priority" {
			found = true
		}
	}
	if !found {
		t.Fatalf("drift = %v, want added:priority", sum.Drift)
	}
	fmt.Fprintln(os.Stderr, "drift detail:", sum.Drift)
}
