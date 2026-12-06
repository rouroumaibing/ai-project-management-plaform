package ledger

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// 全量落地能力的期望值来源：design.md B1 #3 / B4 / B5 / B5b、plan.md M1/M2。
// 数据隔离：每个用例用时间戳 project，乱序可跑。

func uniqueProject(tag string) string {
	return fmt.Sprintf("full-%s-%d", tag, time.Now().UnixNano())
}

func TestFullCapabilities_ExtSchemaAndRelations(t *testing.T) {
	ctx := context.Background()
	key := "ext_key_" + fmt.Sprint(time.Now().UnixNano())
	if err := store.RegisterExtSchema(ctx, key, "string", "test field", 1, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := store.ValidateExt(ctx, map[string]any{key: "ok"}, false); err != nil {
		t.Fatalf("validate registered: %v", err)
	}
	if err := store.ValidateExt(ctx, map[string]any{key: 42}, false); err == nil {
		t.Fatal("expect type violation")
	}
	if err := store.ValidateExt(ctx, map[string]any{"unregistered": "x"}, true); err == nil {
		t.Fatal("strict mode must reject unregistered key")
	}

	project := uniqueProject("rel")
	e1, _ := sampleEntity("rel-a")
	e1.ScopeProject = project
	e2, _ := sampleEntity("rel-b")
	e2.ScopeProject = project
	id1, err := store.CreateEntity(ctx, "tester", e1)
	if err != nil {
		t.Fatalf("create a: %v", err)
	}
	id2, err := store.CreateEntity(ctx, "tester", e2)
	if err != nil {
		t.Fatalf("create b: %v", err)
	}
	if err := store.LinkEntities(ctx, id1, id2, "blocks", "tester"); err != nil {
		t.Fatalf("link: %v", err)
	}
	links, err := store.LinksFor(ctx, id1)
	if err != nil || len(links) != 1 || links[0].Relation != "blocks" {
		t.Fatalf("links = %v, err = %v", links, err)
	}
	initiative, _ := sampleEntity("initiative")
	initiative.Type = "initiative"
	initiative.ScopeProject = project
	iid, err := store.CreateEntity(ctx, "tester", initiative)
	if err != nil {
		t.Fatalf("create initiative: %v", err)
	}
	if err := store.SetInitiativeRequirements(ctx, iid, []string{id1, id2}, "tester"); err != nil {
		t.Fatalf("set requirements: %v", err)
	}
	reqs, err := store.RequirementsFor(ctx, iid)
	if err != nil || len(reqs) != 2 {
		t.Fatalf("requirements = %v, err = %v", reqs, err)
	}
}

func TestFullCapabilities_SuggestionsCapped(t *testing.T) {
	ctx := context.Background()
	project := uniqueProject("suggest")
	for i := 0; i < 12; i++ {
		e, _ := sampleEntity(fmt.Sprintf("s%d", i))
		e.ScopeProject = project
		e.Owner = fmt.Sprintf("u-%d", i%3)
		e.Ext = map[string]any{"severity": "S2"} // mitigation 必填缺失
		if _, err := store.CreateEntity(ctx, "tester", e); err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}
	got, err := store.BuildSuggestions(ctx, "tester", project, 2)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("suggestions = %d, want 6 (3 owners x cap 2), got %+v", len(got), got)
	}
	byOwner := map[string]int{}
	for _, s := range got {
		byOwner[s.Owner]++
	}
	for owner, n := range byOwner {
		if n != 2 {
			t.Fatalf("owner %s got %d suggestions, want 2", owner, n)
		}
	}
	// 幂等：同周重跑不增条目
	again, err := store.BuildSuggestions(ctx, "tester", project, 2)
	if err != nil || len(again) != 6 {
		t.Fatalf("idempotent rebuild = %d, err = %v", len(again), err)
	}
}

func TestFullCapabilities_ProvenanceConflict(t *testing.T) {
	ctx := context.Background()
	project := uniqueProject("prov")
	e, _ := sampleEntity("prov")
	e.ScopeProject = project
	id, err := store.CreateEntity(ctx, "tester", e)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := store.AppendProvenance(ctx, "tracker", id, "target_date", "tracker", "R-1", "2026-12-20", time.Now()); err != nil {
		t.Fatalf("append tracker: %v", err)
	}
	if err := store.AppendProvenance(ctx, "sheet", id, "target_date", "sheet", "S-1", "2027-01-15", time.Now()); err != nil {
		t.Fatalf("append sheet: %v", err)
	}
	conflicts, err := store.ProvenanceConflicts(ctx, project)
	if err != nil || len(conflicts) != 1 {
		t.Fatalf("conflicts = %+v, err = %v", conflicts, err)
	}
	c := conflicts[0]
	if c.SourceA != "sheet" || c.SourceB != "tracker" {
		t.Fatalf("unexpected conflict pair: %+v", c)
	}
}

func TestFullCapabilities_CursorAndGroups(t *testing.T) {
	ctx := context.Background()
	source := "cursor-" + fmt.Sprint(time.Now().UnixNano())
	if _, ok, err := store.LoadCursor(ctx, source); err != nil || ok {
		t.Fatalf("missing cursor should be not found: ok=%v err=%v", ok, err)
	}
	if err := store.SaveCursor(ctx, source, "cursor-42"); err != nil {
		t.Fatalf("save cursor: %v", err)
	}
	cursor, ok, err := store.LoadCursor(ctx, source)
	if err != nil || !ok || cursor != "cursor-42" {
		t.Fatalf("cursor = %q ok=%v err=%v", cursor, ok, err)
	}

	grp := "group-" + fmt.Sprint(time.Now().UnixNano())
	project := uniqueProject("group")
	if err := store.SetGroupProjects(ctx, grp, []string{project}, "tester"); err != nil {
		t.Fatalf("set groups: %v", err)
	}
	projects, err := store.ProjectsForGroups(ctx, []string{grp})
	if err != nil || len(projects) != 1 || projects[0] != project {
		t.Fatalf("projects = %v, err = %v", projects, err)
	}
}
