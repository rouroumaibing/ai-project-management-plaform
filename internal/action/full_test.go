package action

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// 期望值来源：docs/design/cross-domain-full-landing.md §3 #5/#6；plan.md 红线 #1/#4/D1/D2。
// 数据隔离：每个用例独立 project；env 用 t.Setenv，不污染其它用例。

func TestApprovalGate_DefaultDeny(t *testing.T) {
	t.Setenv("AIPM_REAL_TOUCH", "")
	ctx := context.Background()
	project := fmt.Sprintf("gate-off-%d", time.Now().UnixNano())
	_, err := engine.PlanReal(ctx, "tester", project, "internal")
	if !errors.Is(err, ErrRealTouchDisabled) {
		t.Fatalf("default PlanReal err = %v, want ErrRealTouchDisabled", err)
	}
}

func TestRealTouchApprovalAndEffect(t *testing.T) {
	t.Setenv("AIPM_REAL_TOUCH", "true")
	t.Setenv("AIPM_TOUCH_DAILY_BUDGET", "20")
	ctx := context.Background()
	project := fmt.Sprintf("real-touch-%d", time.Now().UnixNano())
	seedRisk(t, project, "real-1", "S1", map[string]any{"mitigation": ""})
	if _, _, err := engine.EvaluateRules(ctx, "tester", project); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	plans, err := engine.PlanReal(ctx, "tester", project, "internal")
	if err != nil || len(plans) != 1 {
		t.Fatalf("plans = %d err=%v, want 1", len(plans), err)
	}
	if plans[0].Shadow {
		t.Fatal("PlanReal must not create shadow records")
	}
	// L1 之外必须审批；先用 mcp 来源验证 L3 硬闸。
	mp := fmt.Sprintf("mcp-touch-%d", time.Now().UnixNano())
	seedRisk(t, mp, "mcp-1", "S1", map[string]any{"mitigation": ""})
	if _, _, err := engine.EvaluateRules(ctx, "tester", mp); err != nil {
		t.Fatalf("evaluate mcp: %v", err)
	}
	mcpPlans, err := engine.PlanReal(ctx, "tester", mp, "mcp")
	if err != nil || len(mcpPlans) != 1 {
		t.Fatalf("mcp plans = %d err=%v", len(mcpPlans), err)
	}
	sent := 0
	send := func(_ context.Context, _ Touchpoint) error { sent++; return nil }
	if _, err := engine.DispatchApproved(ctx, "tester", "", send); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("dispatch without approval err = %v, want ErrApprovalRequired", err)
	}
	if sent != 0 {
		t.Fatalf("partial side effect: sent=%d before approval check completed", sent)
	}
	corr := correlationID(ctx, t, mcpPlans[0].ID)
	if err := engine.RecordApproval(ctx, "approver-1", mcpPlans[0].ID, "approved", "checked", corr); err != nil {
		t.Fatalf("approve: %v", err)
	}
	n, err := engine.DispatchApproved(ctx, "tester", corr, send)
	if err != nil || n != 1 || sent != 1 {
		t.Fatalf("dispatch = %d sent=%d err=%v, want 1", n, sent, err)
	}
	var status string
	if err := store.pool.QueryRow(ctx, `select status from action_effects where touchpoint_id=$1`, mcpPlans[0].ID).Scan(&status); err != nil || status != "sent" {
		t.Fatalf("effect status = %q err=%v, want sent", status, err)
	}
	if err := engine.WithdrawEffect(ctx, "tester", effectID(ctx, t, mcpPlans[0].ID), "mistake"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
}

func effectID(ctx context.Context, t *testing.T, tpID int64) int64 {
	t.Helper()
	var id int64
	if err := store.pool.QueryRow(ctx, `select id from action_effects where touchpoint_id=$1`, tpID).Scan(&id); err != nil {
		t.Fatalf("effect id: %v", err)
	}
	return id
}

func correlationID(ctx context.Context, t *testing.T, tpID int64) string {
	t.Helper()
	var corr string
	if err := store.pool.QueryRow(ctx, `select correlation_id from action_effects where touchpoint_id=$1`, tpID).Scan(&corr); err != nil {
		t.Fatalf("correlation id: %v", err)
	}
	return corr
}

func TestSnoozeEscalateAndActionableRate(t *testing.T) {
	ctx := context.Background()
	project := fmt.Sprintf("budget-rate-%d", time.Now().UnixNano())
	seedRisk(t, project, "rate-1", "S1", map[string]any{"mitigation": ""})
	if _, _, err := engine.EvaluateRules(ctx, "tester", project); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	shadow, err := engine.DispatchShadow(ctx, "tester", project, "internal")
	if err != nil || len(shadow) != 1 {
		t.Fatalf("shadow = %d err=%v, want 1", len(shadow), err)
	}
	if err := engine.RecordDisposition(ctx, shadow[0].ID, "mitigate", "owner accepted"); err != nil {
		t.Fatalf("disposition: %v", err)
	}
	rate, err := engine.ActionableRateReport(ctx, project)
	if err != nil || rate.Total != 1 || rate.Actionable != 1 || rate.Rate != 1 {
		t.Fatalf("rate = %+v err=%v, want 100%%", rate, err)
	}
	var devID int64
	if err := store.pool.QueryRow(ctx, `select id from action_deviations where scope_project=$1`, project).Scan(&devID); err != nil {
		t.Fatalf("deviation id: %v", err)
	}
	if err := engine.Snooze(ctx, "tester", devID, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("snooze: %v", err)
	}
	n, err := engine.EscalateOverdue(ctx, "tester", project, -time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("escalated = %d err=%v, want 1", n, err)
	}
	var state string
	if err := store.pool.QueryRow(ctx, `select state from action_deviations where id=$1`, devID).Scan(&state); err != nil || state == "open" {
		t.Fatalf("state after escalation = %q err=%v", state, err)
	}
}
