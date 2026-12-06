package semantic

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// E-AC1..AC3：个人层访问日志（design.md C6 ②⑤ / DRD 附 A / plan.md gate #7）。
// 期望值来源：只有实际看到个人任务明细的 PM 会留下记录；被访问人本人可查，他人不可查。

func TestPersonalAccess_LoggedAndSubjectScoped(t *testing.T) {
	ctx := context.Background()
	eng := NewEngine(store)
	subject := fmt.Sprintf("u-access-%d", time.Now().UnixNano())
	entity := seedEntity(t, "access", "project-alpha", "task", "open", subject, "")
	pm := Caller{User: "u-pm-access", Role: RolePM, Projects: []string{"project-alpha"}}

	rows, err := eng.Query(ctx, pm, ledger.EntityFilter{Project: "project-alpha", Type: "task"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.ID == entity.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("seeded task not visible to PM")
	}

	ownerCaller := Caller{User: subject, Role: RolePM, Projects: []string{"project-alpha"}}
	logs, err := eng.PersonalAccessFor(ctx, ownerCaller, subject)
	if err != nil || len(logs) == 0 {
		t.Fatalf("subject must see access logs: len=%d err=%v", len(logs), err)
	}
	hit := false
	for _, l := range logs {
		if l.EntityID == entity.ID && l.Actor == pm.User && l.Reason == "personal_task_detail" {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("missing access entry for %s: %+v", entity.ID, logs)
	}

	other := Caller{User: "u-other-access", Role: RolePM, Projects: []string{"project-alpha"}}
	if _, err := eng.PersonalAccessFor(ctx, other, subject); err != ErrForbidden {
		t.Fatalf("other user must be forbidden: %v", err)
	}
}

func TestPersonalAccess_ExecDoesNotLog(t *testing.T) {
	ctx := context.Background()
	eng := NewEngine(store)
	subject := fmt.Sprintf("u-access-exec-%d", time.Now().UnixNano())
	seedEntity(t, "access-exec", "project-alpha", "task", "open", subject, "")
	exec := Caller{User: "u-exec-access", Role: RoleExec}
	rows, err := eng.Query(ctx, exec, ledger.EntityFilter{Project: "project-alpha", Type: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("exec must not see task detail: %+v", rows)
	}
	logs, err := eng.PersonalAccessFor(ctx, Caller{User: subject, Role: RolePM}, subject)
	if err != nil || len(logs) != 0 {
		t.Fatalf("no access should be logged for masked rows: len=%d err=%v", len(logs), err)
	}
}
