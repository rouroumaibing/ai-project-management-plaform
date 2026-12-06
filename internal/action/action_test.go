package action

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// E-A1..A4（期望值来源：m5-action-layer.md 契约 §2/§3 + C2 可补救性分层）。

var (
	ledgerStore *ledger.Store
	store       *Store
	engine      *Engine
)

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "action tests: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()
	ledgerStore, err = ledger.Open(ctx, cfg.AdminDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open ledger: %v\n", err)
		os.Exit(1)
	}
	if err := ledgerStore.Migrate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "migrate ledger: %v\n", err)
		os.Exit(1)
	}
	store = NewStore(ledgerStore.Pool())
	if err := store.Migrate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "migrate action: %v\n", err)
		os.Exit(1)
	}
	engine = NewEngine(store, ledgerStore, nil)
	code := m.Run()
	ledgerStore.Close()
	os.Exit(code)
}

func seedRisk(t *testing.T, project, ref, severity string, ext map[string]any) string {
	t.Helper()
	if ext == nil {
		ext = map[string]any{}
	}
	if severity != "" {
		ext["severity"] = severity
	}
	e := ledger.Entity{
		Type: "risk", Title: "risk-" + ref, Status: "open", Trust: "confirmed",
		Owner: "owner-" + ref, ScopeProject: project, SourceSystem: "test", SourceRef: ref, Ext: ext,
	}
	id, err := ledgerStore.CreateEntity(context.Background(), "test", e)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return id
}

// A1：规则评估 → 偏差建立且去重（重评估不重复建）。
func TestEvaluateRules_CreatesAndDedupes(t *testing.T) {
	ctx := context.Background()
	proj := "proj-act-" + fmt.Sprint(time.Now().UnixNano())
	seedRisk(t, proj, "A1-"+proj, "S0", nil) // 无 mitigation → 偏差
	seedRisk(t, proj, "A1b-"+proj, "S0", map[string]any{"mitigation": "hedge"})
	seedRisk(t, proj, "A1c-"+proj, "S2", nil) // 不在关注 severity 内

	created, open, err := engine.EvaluateRules(ctx, "engine", proj)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if created != 1 || open != 1 {
		t.Fatalf("created=%d open=%d, want 1/1（有 mitigation 与 S2 不计）", created, open)
	}
	created2, open2, err := engine.EvaluateRules(ctx, "engine", proj)
	if err != nil {
		t.Fatalf("re-evaluate: %v", err)
	}
	if created2 != 0 || open2 != 1 {
		t.Fatalf("re-evaluate created=%d open=%d, want 0/1（去重）", created2, open2)
	}
}

// A2：影子触达——shadow=true、零真实发送、投影无自由文本（不含 title 类字段）。
func TestDispatchShadow_NoRealSend_NoFreeText(t *testing.T) {
	ctx := context.Background()
	proj := "proj-dis-" + fmt.Sprint(time.Now().UnixNano())
	seedRisk(t, proj, "A2-"+proj, "S1", nil)
	if _, _, err := engine.EvaluateRules(ctx, "engine", proj); err != nil {
		t.Fatal(err)
	}
	tps, err := engine.DispatchShadow(ctx, "engine", proj, "loop")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if len(tps) != 1 {
		t.Fatalf("touchpoints = %d, want 1", len(tps))
	}
	tp := tps[0]
	if !tp.Shadow {
		t.Fatal("touchpoint must be shadow (zero real send)")
	}
	if tp.Level != "L1" || tp.Contaminated {
		t.Fatalf("loop-sourced touchpoint must be L1 clean, got %s/%v", tp.Level, tp.Contaminated)
	}
	b, _ := json.Marshal(tp.Projection)
	projStr := string(b)
	for _, forbidden := range []string{"title", "risk-A2"} {
		if strings.Contains(projStr, forbidden) {
			t.Fatalf("projection must not contain free text %q: %s", forbidden, projStr)
		}
	}
	if !strings.Contains(projStr, "rule_id") || !strings.Contains(projStr, "entity_id") {
		t.Fatalf("projection must contain structured keys: %s", projStr)
	}
	// 持久化面也是影子（数据库里 shadow=true）
	rows, err := engine.ListTouchpoints(ctx, proj, 10)
	if err != nil || len(rows) != 1 || !rows[0].Shadow {
		t.Fatalf("persisted touchpoints: %v %+v", err, rows)
	}
}

// A3：MCP 来源 → L3 + 受污染，无降级参数。
func TestClassifyLevel_MCPContaminated(t *testing.T) {
	level, contaminated := ClassifyLevel("mcp")
	if level != "L3" || !contaminated {
		t.Fatalf("mcp source = %s/%v, want L3/true", level, contaminated)
	}
	level, contaminated = ClassifyLevel("loop")
	if level != "L1" || contaminated {
		t.Fatalf("loop source = %s/%v, want L1/false", level, contaminated)
	}
	// source 来自 actiond 的查询参数：大小写/空白变体不得把 MCP 输入降级为 L1。
	// 旧断言把 "mcp " 视为 L1，等于给调用方一个降级旁路，已按第一性原理纠正。
	for _, variant := range []string{"mcp ", " MCP ", "MCP", "mcp\t"} {
		level, dirty := ClassifyLevel(variant)
		if level != "L3" || !dirty {
			t.Fatalf("variant %q bypassed MCP classification: %s/%v", variant, level, dirty)
		}
	}
}

// A4：偏差状态机——合法迁移成功；非法拒绝；resolved 不复活。
func TestDeviationTransitions(t *testing.T) {
	ctx := context.Background()
	proj := "proj-tr-" + fmt.Sprint(time.Now().UnixNano())
	seedRisk(t, proj, "A4-"+proj, "S0", nil)
	if _, _, err := engine.EvaluateRules(ctx, "engine", proj); err != nil {
		t.Fatal(err)
	}
	var devID int64
	if err := store.pool.QueryRow(ctx,
		"select id from action_deviations where scope_project = $1 limit 1", proj).Scan(&devID); err != nil {
		t.Fatalf("load deviation: %v", err)
	}
	for _, step := range []string{"acknowledged", "snoozed", "acknowledged", "resolved"} {
		if err := engine.Transition(ctx, "pm", devID, step); err != nil {
			t.Fatalf("transition to %s: %v", step, err)
		}
	}
	// resolved 不复活
	if err := engine.Transition(ctx, "pm", devID, "open"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("resolved must not revive, got: %v", err)
	}
	if err := engine.Transition(ctx, "pm", devID, "acknowledged"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("resolved -> acknowledged must fail, got: %v", err)
	}
}

var _ = json.Marshal
