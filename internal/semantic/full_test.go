package semantic

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// 期望值来源：docs/design/cross-domain-full-landing.md §3 #3/#4（RBAC+ABAC 属性、结果自带新鲜度）。

func TestQuery_GroupScopeAndFreshness(t *testing.T) {
	ctx := context.Background()
	project := fmt.Sprintf("group-fresh-%d", time.Now().UnixNano())
	grp := "grp-" + fmt.Sprint(time.Now().UnixNano())
	if err := store.SetGroupProjects(ctx, grp, []string{project}, "tester"); err != nil {
		t.Fatalf("set group: %v", err)
	}
	e := ledger.Entity{
		Type: "risk", Title: "group scoped risk", Status: "open", Trust: "confirmed",
		Owner: "u-group", ScopeProject: project, SourceSystem: "sheet", SourceRef: "group-1",
		Ext: map[string]any{"severity": "S1", "freshness": "stale"},
	}
	id, err := store.CreateEntity(ctx, "tester", e)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	eng := NewEngine(store)

	// 直接项目白名单为空，只有可信组属性 → 可见（组补充数据范围，不伪造身份）。
	caller := Caller{User: "u-group", Role: RolePM, Groups: []string{grp}}
	rows, err := eng.Query(ctx, caller, ledger.EntityFilter{Project: project})
	if err != nil || len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("group rows = %d err=%v, want 1", len(rows), err)
	}
	if rows[0].Freshness != "stale" {
		t.Fatalf("freshness = %q, want stale", rows[0].Freshness)
	}

	// 无组、无白名单 = 零可见（默认拒绝不因新字段放宽）。
	zero, err := eng.Query(ctx, Caller{User: "u-group", Role: RolePM}, ledger.EntityFilter{Project: project})
	if err != nil || len(zero) != 0 {
		t.Fatalf("zero scope rows = %d err=%v, want 0", len(zero), err)
	}
	// 组属性伪造：未注册的组名不能越权。
	forged, err := eng.Query(ctx, Caller{User: "u-group", Role: RolePM, Groups: []string{"not-a-group"}}, ledger.EntityFilter{Project: project})
	if err != nil || len(forged) != 0 {
		t.Fatalf("forged group rows = %d err=%v, want 0", len(forged), err)
	}
}
