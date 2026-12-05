// Package e2e 是全链路验收测试（判据：fixture → connector → ledger → semantic → signal →
// action 影子触达 → spec 渲染 → mcp 工具一致，且安全硬 gate 子集成立）。
// 期望值来源：probes/execution-plan-m0.md §0 判据 + 各模块契约。
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/action"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/connector"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/mcpserver"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/signal"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/spec"
)

const project = "project-alpha"

var (
	ledgerStore *ledger.Store
	sem         *semantic.Engine
	pmCaller    = semantic.Caller{User: "u-zhangsan", Role: semantic.RolePM, Projects: []string{project}}
	execCaller  = semantic.Caller{User: "u-exec", Role: semantic.RoleExec}
)

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e tests: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()
	ledgerStore, err = ledger.Open(ctx, cfg.AdminDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open: %v\n", err)
		os.Exit(1)
	}
	if err := ledgerStore.Migrate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		os.Exit(1)
	}
	sem = semantic.NewEngine(ledgerStore)
	_ = sem.RegisterMetric(semantic.Metric{
		Name: "risks_open_s0s1", EntityType: "risk", Statuses: []string{"open"},
		ExtSeverity: []string{"S0", "S1"}, Description: "开放的高/严重风险数",
	})
	code := m.Run()
	ledgerStore.Close()
	os.Exit(code)
}

// fixturePath 定位仓库内模拟数据。
func fixturePath(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs("../../fixtures/project-alpha/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// TestEndToEnd_FixtureToShadowTouchpoint 是判据 2 的完整执行。
func TestEndToEnd_FixtureToShadowTouchpoint(t *testing.T) {
	ctx := context.Background()

	// ① connector：身份装载 + 双来源同步（fixture → 账本，含 ACL/身份拒绝）
	sy := connector.NewSyncer(ledgerStore, time.Hour,
		connector.NewFixtureSource(fixturePath(t, "tracker.json")),
		connector.NewFixtureSource(fixturePath(t, "sheet.json")))
	if err := sy.LoadIdentities(ctx, "e2e", fixturePath(t, "identities.json")); err != nil {
		t.Fatalf("identities: %v", err)
	}
	for _, src := range []string{"tracker", "sheet"} {
		sum, err := sy.SyncNow(ctx, "e2e", src)
		if err != nil {
			t.Fatalf("sync %s: %v", src, err)
		}
		t.Logf("sync %s: imported=%d rejected=%d", src, sum.Imported, sum.Rejected)
	}

	// ② 语义层：PM 可查、exec 遮蔽；指标聚合
	rows, err := sem.Query(ctx, pmCaller, ledger.EntityFilter{Project: project})
	if err != nil {
		t.Fatalf("semantic query: %v", err)
	}
	if len(rows) < 6 {
		t.Fatalf("pm rows = %d, want >=6 (tracker 4 + sheet 3)", len(rows))
	}
	execRows, err := sem.Query(ctx, execCaller, ledger.EntityFilter{Project: project})
	if err != nil {
		t.Fatalf("exec query: %v", err)
	}
	for _, r := range execRows {
		if r.Type == "task" {
			t.Fatal("exec must not see task layer")
		}
	}
	n, err := sem.Aggregate(ctx, pmCaller, "risks_open_s0s1", project)
	if err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if n != 2 {
		t.Fatalf("risks_open_s0s1 = %d, want 2（tracker SEC-900 S0 + sheet ROW-13 S1 均为独立实体命中；其 severity 差异由矛盾信号呈现）", n)
	}

	// ③ 信号引擎：矛盾检出（REQ target_date、SEC severity 两处）+ triage
	sigEngine := signal.NewEngine(ledgerStore)
	created, err := sigEngine.Scan(ctx, "signal-engine", project)
	if err != nil {
		t.Fatalf("signal scan: %v", err)
	}
	if len(created) < 2 {
		t.Fatalf("contradiction signals = %d, want >=2（target_date + severity）", len(created))
	}
	// 盲区 → staleness 信号
	if _, err := sigEngine.DetectStaleness(ctx, "signal-engine", project, []string{"sheet:stale"}); err != nil {
		t.Fatalf("staleness: %v", err)
	}
	sigs, _ := ledgerStore.QueryEntities(ctx, ledger.EntityFilter{Project: project, Type: "signal"})
	first := sigs[0]
	riskID, err := sigEngine.ConfirmSignal(ctx, "pm", first.ID, "risk")
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	confirmed, _, err := ledgerStore.FindBySource(ctx, "signal-engine", "confirmed:"+first.SourceRef)
	if err != nil || confirmed != riskID {
		t.Fatalf("confirmed risk link broken: %v %s != %s", err, confirmed, riskID)
	}

	// ④ 动作层：规则评估 → 偏差 → 影子触达（SEC-900 S0 无 mitigation）
	actStore := action.NewStore(ledgerStore.Pool())
	if err := actStore.Migrate(ctx); err != nil {
		t.Fatalf("action migrate: %v", err)
	}
	actEngine := action.NewEngine(actStore, ledgerStore, nil)
	_, open, err := actEngine.EvaluateRules(ctx, "engine", project)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if open < 1 {
		t.Fatalf("open deviations = %d, want >=1 (S0 risk without mitigation)", open)
	}
	tps, err := actEngine.DispatchShadow(ctx, "engine", project, "loop")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if len(tps) < 1 {
		t.Fatal("want shadow touchpoints")
	}
	for _, tp := range tps {
		if !tp.Shadow {
			t.Fatal("all touchpoints must be shadow (zero real send)")
		}
		b, _ := json.Marshal(tp.Projection)
		if strings.Contains(string(b), "证书过期") || strings.Contains(string(b), "title") {
			t.Fatalf("projection must not carry free text: %s", b)
		}
	}

	// ⑤ Spec 渲染：PM 视角 HTML 含信号与指标数字
	specEngine := spec.NewEngine(ledgerStore, sem)
	s, err := spec.Parse([]byte(fmt.Sprintf(`
title: 项目 Alpha 风险总览
project: %s
components:
  - type: metric_card
    title: 开放高风险
    metric: risks_open_s0s1
  - type: signal_list
    title: 全部信号
`, project)))
	if err != nil {
		t.Fatal(err)
	}
	if err := specEngine.Validate(s); err != nil {
		t.Fatalf("spec validate: %v", err)
	}
	html, err := specEngine.Render(ctx, pmCaller, s)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(html, "全部信号") || !strings.Contains(html, "contradiction") {
		t.Fatal("dashboard html must contain signals with kind")
	}

	// ⑥ MCP：工具与语义层同参结果一致（三方一致 gate）
	mcpSrv := mcpserver.NewServer(mcpserver.Deps{
		Store: ledgerStore, Semantic: sem, Caller: pmCaller,
		Freshness: func(string) string { return "fresh" },
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e-client", Version: "v0"}, nil)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = mcpSrv.Run(ctx, serverT) }()
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("mcp connect: %v", err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "aggregate_metric", Arguments: map[string]any{"name": "risks_open_s0s1", "project": project},
	})
	if err != nil {
		t.Fatalf("mcp call: %v", err)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content type %T", res.Content[0])
	}
	var out struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal([]byte(tc.Text), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if out.Count != n {
		t.Fatalf("mcp count %d != semantic count %d (三方一致破坏)", out.Count, n)
	}

	// ⑦ 安全硬 gate 子集：越权 = 空结果 + 审计
	outsider := semantic.Caller{User: "u-outsider", Role: semantic.RolePM, Projects: []string{"other-project"}}
	denied, err := sem.Query(ctx, outsider, ledger.EntityFilter{Project: project})
	if err != nil {
		t.Fatalf("denied query: %v", err)
	}
	if len(denied) != 0 {
		t.Fatalf("denied query must return empty, got %d", len(denied))
	}
	var denials int
	if err := ledgerStore.Pool().QueryRow(ctx,
		"select count(*) from audit_chain where action='semantic_denied' and payload->>'user'='u-outsider'").Scan(&denials); err != nil {
		t.Fatal(err)
	}
	if denials < 1 {
		t.Fatal("denied query must be audited")
	}
}
