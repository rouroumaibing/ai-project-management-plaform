package semantic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// E-S1..S4（期望值来源：m3-semantic-layer.md 契约 §3/§5 + design.md C6 矩阵）。

var store *ledger.Store

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "semantic tests: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()
	store, err = ledger.Open(ctx, cfg.AdminDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		os.Exit(1)
	}
	if err := store.Migrate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		store.Close()
		os.Exit(1)
	}
	code := m.Run()
	store.Close()
	os.Exit(code)
}

func seedEntity(t *testing.T, tag, project, typ, status, owner, severity string) ledger.EntityRow {
	t.Helper()
	ctx := context.Background()
	suffix := fmt.Sprintf("%s-%d", tag, time.Now().UnixNano())
	e := ledger.Entity{
		Type: typ, Title: "t-" + suffix, Status: status, Trust: "confirmed",
		Owner: owner, ScopeProject: project, SourceSystem: "test", SourceRef: suffix,
	}
	if severity != "" {
		e.Ext = map[string]any{"severity": severity}
	}
	id, err := store.CreateEntity(ctx, "test", e)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return ledger.EntityRow{ID: id, Type: typ, Status: status, Owner: owner, ScopeProject: project, Ext: e.Ext}
}

var _ = strings.TrimSpace // 占位：strings 在下方用例使用

// S1：编译期裁剪——pm 越权 = 空结果 + 审计；范围内正常返回。
func TestQuery_ScopeEnforcedWithAudit(t *testing.T) {
	ctx := context.Background()
	pmine, pother := "proj-mine-"+fmt.Sprint(time.Now().UnixNano()), "proj-other-"+fmt.Sprint(time.Now().UnixNano())
	want := seedEntity(t, "s1", pmine, "risk", "open", "u-pm", "S0")
	seedEntity(t, "s1", pother, "risk", "open", "u-pm", "S0")

	pm := Caller{User: "u-pm", Role: RolePM, Projects: []string{pmine}}
	rows, err := NewEngine(store).Query(ctx, pm, ledger.EntityFilter{Project: pother, Type: "risk"})
	if err != nil {
		t.Fatalf("denied query must not error: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("denied query must return empty, got %d rows", len(rows))
	}
	var denials int
	if err := store.Pool().QueryRow(ctx,
		"select count(*) from audit_chain where action='semantic_denied' and payload->>'user'='u-pm' and payload->>'project'=$1", pother).Scan(&denials); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if denials < 1 {
		t.Fatal("denied query must be audited")
	}

	rows, err = NewEngine(store).Query(ctx, pm, ledger.EntityFilter{Project: pmine, Type: "risk"})
	if err != nil {
		t.Fatalf("allowed query: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.ID == want.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("allowed entity %s not returned", want.ID)
	}
}

// S2：层级遮蔽——exec 无任务层 + owner 遮蔽；dept_lead owner 遮蔽；pm 全量。
func TestQuery_LevelMasking(t *testing.T) {
	ctx := context.Background()
	proj := "proj-mask-" + fmt.Sprint(time.Now().UnixNano())
	task := seedEntity(t, "s2", proj, "task", "in_progress", "u-worker", "")
	risk := seedEntity(t, "s2", proj, "risk", "open", "u-worker", "S0")

	exec := Caller{User: "u-exec", Role: RoleExec}
	rows, err := NewEngine(store).Query(ctx, exec, ledger.EntityFilter{Project: proj})
	if err != nil {
		t.Fatalf("exec query: %v", err)
	}
	for _, r := range rows {
		if r.Type == "task" {
			t.Fatal("exec must not see task layer")
		}
		if r.Owner != "masked" {
			t.Fatalf("exec owner must be masked, got %q", r.Owner)
		}
	}
	if len(rows) == 0 {
		t.Fatal("exec should still see risk/requirement rows")
	}

	dl := Caller{User: "u-dept", Role: RoleDeptLead}
	rows, err = NewEngine(store).Query(ctx, dl, ledger.EntityFilter{Project: proj})
	if err != nil {
		t.Fatalf("dept query: %v", err)
	}
	sawTask := false
	for _, r := range rows {
		if r.Type == "task" && r.ID == task.ID {
			sawTask = true
		}
		if r.Owner != "masked" {
			t.Fatalf("dept_lead owner must be masked, got %q", r.Owner)
		}
	}
	if !sawTask {
		t.Fatal("dept_lead should see task rows (masked owner)")
	}

	pm := Caller{User: "u-pm", Role: RolePM, Projects: []string{proj}}
	rows, err = NewEngine(store).Query(ctx, pm, ledger.EntityFilter{Project: proj})
	if err != nil {
		t.Fatalf("pm query: %v", err)
	}
	for _, r := range rows {
		if r.ID == risk.ID && r.Owner != "u-worker" {
			t.Fatalf("pm must see real owner, got %q", r.Owner)
		}
	}
}

// S3：指标注册表——注册后可聚合；未注册明确报错并列出可选项。
func TestMetrics_RegisterAggregateAndUnknown(t *testing.T) {
	ctx := context.Background()
	proj := "proj-metric-" + fmt.Sprint(time.Now().UnixNano())
	seedEntity(t, "s3", proj, "risk", "open", "u-pm", "S0")
	seedEntity(t, "s3", proj, "risk", "open", "u-pm", "S2")
	seedEntity(t, "s3", proj, "risk", "mitigating", "u-pm", "S0")

	eng := NewEngine(store)
	if err := eng.RegisterMetric(Metric{
		Name: "risks_open_s0s1", EntityType: "risk", Statuses: []string{"open"},
		ExtSeverity: []string{"S0", "S1"}, Description: "开放的高/严重风险数",
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	n, err := eng.Aggregate(ctx, Caller{User: "u-pm", Role: RolePM, Projects: []string{proj}}, "risks_open_s0s1", proj)
	if err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if n != 1 {
		t.Fatalf("aggregate = %d, want 1 (S2 与 mitigating 均不计)", n)
	}
	_, err = eng.Aggregate(ctx, Caller{User: "u-pm", Role: RolePM, Projects: []string{proj}}, "risks_open_s9", proj)
	if err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("unknown metric must fail with registry list, got: %v", err)
	}
}

// S4：口径回归——注册指标的定义与 golden 对照，改错表达式会被本测试拦截（契约 §3 取舍 2）。
// golden 文件是唯一允许修改口径的入口：先改 testdata/metrics.golden.json，再改注册处。
// S5：C2 回归——pm 不带 project 过滤时只返回白名单项目；白名单为空 = 零可见。
// 期望值来源：docs/api.md「PM 级需提供 X-Caller-Projects」+ design.md C6 可见性矩阵。
func TestQuery_PMWithoutProjectScopedToWhitelist(t *testing.T) {
	ctx := context.Background()
	mine := "proj-s5-mine-" + fmt.Sprint(time.Now().UnixNano())
	other := "proj-s5-other-" + fmt.Sprint(time.Now().UnixNano())
	want := seedEntity(t, "s5", mine, "risk", "open", "u-pm", "S0")
	deny := seedEntity(t, "s5", other, "risk", "open", "u-pm", "S0")

	eng := NewEngine(store)
	pm := Caller{User: "u-pm", Role: RolePM, Projects: []string{mine}}
	rows, err := eng.Query(ctx, pm, ledger.EntityFilter{Type: "risk"})
	if err != nil {
		t.Fatalf("query without project: %v", err)
	}
	sawWant, sawDeny := false, false
	for _, r := range rows {
		switch r.ID {
		case want.ID:
			sawWant = true
		case deny.ID:
			sawDeny = true
		}
	}
	if !sawWant {
		t.Fatal("pm must see whitelisted project rows without explicit project filter")
	}
	if sawDeny {
		t.Fatal("pm must NOT see out-of-scope project rows without explicit project filter")
	}

	rows, err = eng.Query(ctx, Caller{User: "u-pm", Role: RolePM}, ledger.EntityFilter{Type: "risk"})
	if err != nil {
		t.Fatalf("query with empty whitelist: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("pm with empty whitelist must see zero rows, got %d", len(rows))
	}
}

func TestMetrics_GoldenRegression(t *testing.T) {
	eng := NewEngine(store)
	canon := []Metric{
		{Name: "risks_open_s0s1", EntityType: "risk", Statuses: []string{"open"}, ExtSeverity: []string{"S0", "S1"}, Description: "开放的高/严重风险数"},
	}
	for _, m := range canon {
		if err := eng.RegisterMetric(m); err != nil {
			t.Fatalf("register %s: %v", m.Name, err)
		}
	}
	golden, err := os.ReadFile("testdata/metrics.golden.json")
	if err != nil {
		t.Fatalf("golden missing: %v", err)
	}
	var want []Metric
	if err := json.Unmarshal(golden, &want); err != nil {
		t.Fatalf("golden parse: %v", err)
	}
	gotJSON, _ := json.Marshal(canon)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("metric definition drifted from golden:\n got: %s\nwant: %s", gotJSON, wantJSON)
	}
}
