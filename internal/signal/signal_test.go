package signal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// E-G1..G4（期望值来源：m4-signal-engine.md 契约 §2/§3/§5 + exploration-m0.md）。

var store *ledger.Store

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "signal tests: %v\n", err)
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

func seed(t *testing.T, project, source, ref, title, status, owner string, ext map[string]any) string {
	t.Helper()
	e := ledger.Entity{
		Type: "risk", Title: title, Status: status, Trust: "confirmed",
		Owner: owner, ScopeProject: project, SourceSystem: source, SourceRef: ref, Ext: ext,
	}
	id, err := store.CreateEntity(context.Background(), "test", e)
	if err != nil {
		t.Fatalf("seed %s: %v", ref, err)
	}
	return id
}

// 纯函数离线用例（不需要数据库）：配对与冲突检测。
func TestPureFunctions_MatchAndDetect(t *testing.T) {
	es := []Entity{
		{ID: "1", Title: "登录 模块 重构", Source: "tracker", Status: "in_progress", Ext: map[string]any{"target_date": "2026-12-20"}},
		{ID: "2", Title: "登录模块重构", Source: "sheet", Status: "in_progress", Ext: map[string]any{"target_date": "2027-01-15"}},
		{ID: "3", Title: "无关条目", Source: "sheet", Status: "open"},
	}
	pairs := MatchPairs(es)
	if len(pairs) != 1 || pairs[0].A.ID != "1" || pairs[0].B.ID != "2" {
		t.Fatalf("pairs = %+v, want 1 pair (1,2)", pairs)
	}
	cons := DetectContradictions(pairs[0])
	if len(cons) != 1 || cons[0].Field != "target_date" {
		t.Fatalf("contradictions = %+v, want 1 target_date", cons)
	}
	// 同来源不配对
	same := []Entity{{ID: "a", Title: "X", Source: "tracker"}, {ID: "b", Title: "X", Source: "tracker"}}
	if got := MatchPairs(same); len(got) != 0 {
		t.Fatalf("same-source pairs = %v, want none", got)
	}
	// 单侧缺失不算矛盾
	p := Pair{A: Entity{ID: "a", Source: "x", Ext: map[string]any{"k": "1"}}, B: Entity{ID: "b", Source: "y"}}
	if got := DetectContradictions(p); len(got) != 0 {
		t.Fatalf("missing-side contradictions = %v, want none", got)
	}
}

// G1：矛盾检出——两来源同字段不同值 → signal（trust=confirmed、evidence 两来源并陈、subject_refs）。
func TestScan_DetectsContradiction(t *testing.T) {
	ctx := context.Background()
	proj := "proj-sig-" + fmt.Sprint(time.Now().UnixNano())
	seed(t, proj, "tracker", "R1-"+proj, "证书过期风险", "open", "u-pm", map[string]any{"severity": "S0"})
	seed(t, proj, "sheet", "R2-"+proj, "证书过期风险", "open", "u-pm", map[string]any{"severity": "S1"})

	eng := NewEngine(store)
	ids, err := eng.Scan(ctx, "signal-engine", proj)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(ids) != 1 {
		t.Fatalf("created signals = %d, want 1 (severity 冲突)", len(ids))
	}
	rows, _ := store.QueryEntities(ctx, ledger.EntityFilter{Project: proj, Type: "signal"})
	if len(rows) != 1 || rows[0].Trust != "confirmed" || rows[0].Ext["kind"] != KindContradiction {
		t.Fatalf("signal row wrong: %+v", rows)
	}
	// 幂等：重扫不新建，返回既有信号 id（检测结果稳定）
	ids2, err := eng.Scan(ctx, "signal-engine", proj)
	if err != nil {
		t.Fatalf("rescan: %v", err)
	}
	if len(ids2) != len(ids) {
		t.Fatalf("rescan signals = %d, want %d (idempotent)", len(ids2), len(ids))
	}
}

// G2：triage 认可——生成 risk 双向挂链；重复确认幂等。
func TestConfirm_GeneratesLinkedRisk(t *testing.T) {
	ctx := context.Background()
	proj := "proj-cfm-" + fmt.Sprint(time.Now().UnixNano())
	seed(t, proj, "tracker", "C1-"+proj, "范围蔓延", "open", "u-pm", map[string]any{"severity": "S0"})
	seed(t, proj, "sheet", "C2-"+proj, "范围蔓延", "open", "u-pm", map[string]any{"severity": "S1"})
	eng := NewEngine(store)
	if _, err := eng.Scan(ctx, "signal-engine", proj); err != nil {
		t.Fatal(err)
	}
	sigs, _ := store.QueryEntities(ctx, ledger.EntityFilter{Project: proj, Type: "signal"})
	if len(sigs) != 1 {
		t.Fatalf("signals = %d, want 1", len(sigs))
	}
	if err := eng.TriageSignal(ctx, "pm", sigs[0].ID); err != nil {
		t.Fatalf("triage: %v", err)
	}
	riskID, err := eng.ConfirmSignal(ctx, "pm", sigs[0].ID, "risk")
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	// 双向挂链
	riskRow, found, err := store.FindBySource(ctx, "signal-engine", "confirmed:"+sigs[0].SourceRef)
	if err != nil || !found || riskRow != riskID {
		t.Fatalf("risk link: %v found=%v id=%s want=%s", err, found, riskRow, riskID)
	}
	sigs2, _ := store.QueryEntities(ctx, ledger.EntityFilter{Project: proj, Type: "signal"})
	var confirmedAs any
	for _, s := range sigs2 {
		if s.ID == sigs[0].ID {
			confirmedAs = s.Ext["confirmed_as"]
		}
	}
	if confirmedAs != riskID {
		t.Fatalf("signal confirmed_as = %v, want %s", confirmedAs, riskID)
	}
	// 幂等
	again, err := eng.ConfirmSignal(ctx, "pm", sigs[0].ID, "risk")
	if err != nil || again != riskID {
		t.Fatalf("re-confirm = %s err=%v, want same risk id", again, err)
	}
}

// G3：驳回必附理由——无理由 / other 无文本 / 非词表理由均拒绝；带理由成功。
func TestDismiss_RequiresReason(t *testing.T) {
	ctx := context.Background()
	proj := "proj-dsm-" + fmt.Sprint(time.Now().UnixNano())
	seed(t, proj, "tracker", "D1-"+proj, "重复风险", "open", "u-pm", map[string]any{"severity": "S2"})
	seed(t, proj, "sheet", "D2-"+proj, "重复风险", "open", "u-pm", map[string]any{"severity": "S1"})
	eng := NewEngine(store)
	if _, err := eng.Scan(ctx, "signal-engine", proj); err != nil {
		t.Fatal(err)
	}
	sigs, _ := store.QueryEntities(ctx, ledger.EntityFilter{Project: proj, Type: "signal"})
	if len(sigs) != 1 {
		t.Fatalf("signals = %d, want 1", len(sigs))
	}
	sigID := sigs[0].ID
	// 非词表理由
	if err := eng.DismissSignal(ctx, "pm", sigID, "随便", ""); err == nil || !strings.Contains(err.Error(), "wordlist") {
		t.Fatalf("non-wordlist reason must fail: %v", err)
	}
	// other 无文本
	if err := eng.DismissSignal(ctx, "pm", sigID, "other", ""); err == nil {
		t.Fatal("other without note must fail")
	}
	if err := eng.TriageSignal(ctx, "pm", sigID); err != nil {
		t.Fatalf("triage: %v", err)
	}
	// 合法驳回
	if err := eng.DismissSignal(ctx, "pm", sigID, "duplicate", ""); err != nil {
		t.Fatalf("valid dismiss: %v", err)
	}
	// 已驳回信号再确认 → 非法迁移
	if _, err := eng.ConfirmSignal(ctx, "pm", sigID, "risk"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("confirm after dismiss must be invalid transition, got: %v", err)
	}
}

// G4：staleness / process_fact 检出与幂等。
func TestStalenessAndProcessFacts(t *testing.T) {
	ctx := context.Background()
	proj := "proc-sig-" + fmt.Sprint(time.Now().UnixNano())
	id := seed(t, proj, "tracker", "P1-"+proj, "迁移任务", "in_progress", "u-pm", map[string]any{"target_date": "2026-12-01"})
	// target_date 两次 provenance 写入（改期 ≥1 次，共 2 个不同值）→ process_fact
	if err := store.AppendProvenance(ctx, "test", id, "target_date", "tracker", "P1-"+proj, "2026-12-01", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendProvenance(ctx, "test", id, "target_date", "tracker", "P1-"+proj, "2027-01-05", time.Now()); err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(store)
	ids, err := eng.DetectProcessFacts(ctx, "engine", proj)
	if err != nil {
		t.Fatalf("process facts: %v", err)
	}
	if len(ids) != 1 {
		t.Fatalf("process facts = %d, want 1", len(ids))
	}
	// 幂等
	ids2, err := eng.DetectProcessFacts(ctx, "engine", proj)
	if err != nil || len(ids2) != 0 {
		t.Fatalf("rescan process facts = %d err=%v, want 0", len(ids2), err)
	}
	// staleness：盲区 → 信号；重复盲区不重复建
	created, err := eng.DetectStaleness(ctx, "engine", proj, []string{"sheet:stale", "sheet:stale"})
	if err != nil || len(created) != 1 {
		t.Fatalf("staleness = %d err=%v, want 1", len(created), err)
	}
}

// G9：显式 triage 中间态、盲区冻结与恢复重入队；终态不得被冻结/确认。
func TestSignalStateMachine_TriageFreezeResume(t *testing.T) {
	ctx := context.Background()
	proj := "proj-sm-" + fmt.Sprint(time.Now().UnixNano())
	seed(t, proj, "tracker", "SM1-"+proj, "状态机风险", "open", "u-pm", map[string]any{"severity": "S0"})
	seed(t, proj, "sheet", "SM2-"+proj, "状态机风险", "open", "u-pm", map[string]any{"severity": "S1"})
	eng := NewEngine(store)
	ids, err := eng.Scan(ctx, "engine", proj)
	if err != nil || len(ids) != 1 {
		t.Fatalf("scan = %v err=%v, want 1 signal", ids, err)
	}
	sigID := ids[0]
	if _, err := eng.ConfirmSignal(ctx, "pm", sigID, "risk"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("confirm before triage must fail, got %v", err)
	}
	if err := eng.TriageSignal(ctx, "pm", sigID); err != nil {
		t.Fatalf("triage: %v", err)
	}
	if err := eng.TriageSignal(ctx, "pm", sigID); err != nil {
		t.Fatalf("repeat triage must be idempotent: %v", err)
	}
	if err := eng.FreezeSignal(ctx, "pm", sigID, "sheet"); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if _, err := eng.ConfirmSignal(ctx, "pm", sigID, "risk"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("confirm frozen signal must fail, got %v", err)
	}
	resumed, err := eng.ResumeStaleSignals(ctx, "pm", proj, []string{"sheet:stale"})
	if err != nil || resumed != 1 {
		t.Fatalf("resume = %d err=%v, want 1", resumed, err)
	}
	sig, err := eng.loadSignal(ctx, sigID)
	if err != nil || sig.Status != SigNew {
		t.Fatalf("resumed status = %v err=%v, want new", sig, err)
	}
	if err := eng.TriageSignal(ctx, "pm", sigID); err != nil {
		t.Fatalf("re-triage after resume: %v", err)
	}
	if _, err := eng.ConfirmSignal(ctx, "pm", sigID, "risk"); err != nil {
		t.Fatalf("confirm after re-triage: %v", err)
	}
}

// G9：盲区进入时冻结既有非终态信号，且仍保留独立 staleness 信号；来源恢复后自动重入队。
func TestStalenessFreezesExistingSignal(t *testing.T) {
	ctx := context.Background()
	proj := "proj-frz-" + fmt.Sprint(time.Now().UnixNano())
	seed(t, proj, "tracker", "FR1-"+proj, "盲区冻结风险", "open", "u-pm", map[string]any{"severity": "S0"})
	seed(t, proj, "sheet", "FR2-"+proj, "盲区冻结风险", "open", "u-pm", map[string]any{"severity": "S1"})
	eng := NewEngine(store)
	ids, err := eng.Scan(ctx, "engine", proj)
	if err != nil || len(ids) != 1 {
		t.Fatalf("scan = %v err=%v, want 1 signal", ids, err)
	}
	if _, err := eng.DetectStaleness(ctx, "engine", proj, []string{"sheet:stale"}); err != nil {
		t.Fatalf("staleness: %v", err)
	}
	sig, err := eng.loadSignal(ctx, ids[0])
	if err != nil || sig.Status != SigStaleFrozen {
		t.Fatalf("frozen signal = %+v err=%v, want stale_frozen", sig, err)
	}
	sigs, _ := store.QueryEntities(ctx, ledger.EntityFilter{Project: proj, Type: "signal"})
	var stale int
	for _, s := range sigs {
		if fmt.Sprintf("%v", s.Ext[ledger.ExtKind]) == KindStaleness {
			stale++
		}
	}
	if stale != 1 {
		t.Fatalf("staleness signals = %d, want 1", stale)
	}
	resumed, err := eng.ResumeStaleSignals(ctx, "pm", proj, []string{"sheet:stale"})
	if err != nil || resumed != 1 {
		t.Fatalf("resume = %d err=%v, want 1", resumed, err)
	}
}

// B5b：字段级 provenance 冲突生成 signal，且重复检测幂等。
func TestProvenanceConflictSignal(t *testing.T) {
	ctx := context.Background()
	proj := fmt.Sprintf("prov-signal-%d", time.Now().UnixNano())
	id := seed(t, proj, "tracker", "prov-1", "provenance risk", "open", "u-a",
		map[string]any{"severity": "S1"})
	if err := store.AppendProvenance(ctx, "engine", id, "target_date", "tracker", "prov-1", "2026-12-20", time.Now()); err != nil {
		t.Fatalf("append tracker: %v", err)
	}
	if err := store.AppendProvenance(ctx, "engine", id, "target_date", "sheet", "prov-1", "2027-01-15", time.Now()); err != nil {
		t.Fatalf("append sheet: %v", err)
	}
	eng := NewEngine(store)
	ids, err := eng.DetectProvenanceConflicts(ctx, "engine", proj)
	if err != nil || len(ids) != 1 {
		t.Fatalf("conflict signals = %d err=%v, want 1", len(ids), err)
	}
	again, err := eng.DetectProvenanceConflicts(ctx, "engine", proj)
	if err != nil || len(again) != 1 || again[0] != ids[0] {
		t.Fatalf("rescan = %v err=%v, want same id %s", again, err, ids[0])
	}
}
