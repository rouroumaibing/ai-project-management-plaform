package spec

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

// E-D1..D3（期望值来源：m7-spec-dashboard.md 契约 §3/§5/§6）。

var (
	ledgerStore *ledger.Store
	sem         *semantic.Engine
	engine      *Engine
)

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spec tests: %v\n", err)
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
	engine = NewEngine(ledgerStore, sem)
	code := m.Run()
	ledgerStore.Close()
	os.Exit(code)
}

const specProj = "spec-project"

func seed(t *testing.T, typ, source, ref, title, status, owner string, ext map[string]any) string {
	t.Helper()
	id, err := ledgerStore.CreateEntity(context.Background(), "test", ledger.Entity{
		Type: typ, Title: title, Status: status, Trust: "confirmed",
		Owner: owner, ScopeProject: specProj, SourceSystem: source, SourceRef: ref, Ext: ext,
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return id
}

// D1：Spec 校验/渲染 + 部分降级（未注册指标 → 组件错误卡，整页仍渲染）。
func TestValidateAndRender_PartialDegradation(t *testing.T) {
	ctx := context.Background()
	seed(t, "risk", "tracker", "spec-r1-"+fmt.Sprint(time.Now().UnixNano()), "spec risk", "open", "u-owner", map[string]any{"severity": "S0"})

	yamlSpec := `
title: 迭代风险总览
project: spec-project
components:
  - type: metric_card
    title: 开放高风险
    metric: risks_open_s0s1
  - type: signal_list
    title: 矛盾信号
    kind: contradiction
`
	s, err := Parse([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := engine.Validate(s); err != nil {
		t.Fatalf("validate: %v", err)
	}

	pm := semantic.Caller{User: "u-pm", Role: semantic.RolePM, Projects: []string{specProj}}
	html, err := engine.Render(ctx, pm, s)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(html, "迭代风险总览") {
		t.Fatal("html missing title")
	}

	// 部分降级：引用未注册指标的 spec —— validate 拦截；绕过 validate 直接渲染 → 错误卡而非整页失败
	badYaml := `
title: 坏指标看板
project: spec-project
components:
  - type: metric_card
    title: 坏指标
    metric: not_registered_metric
`
	bad, err := Parse([]byte(badYaml))
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Validate(bad); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("validate must reject unregistered metric, got: %v", err)
	}
	htmlBad, err := engine.Render(ctx, pm, bad)
	if err != nil {
		t.Fatalf("render with bad component must not fail whole page: %v", err)
	}
	if !strings.Contains(htmlBad, "组件错误") || !strings.Contains(htmlBad, "坏指标") {
		t.Fatal("bad component must render as error card (partial degradation)")
	}
}

// D2：权限切片——同一 Spec，PM 见真实 owner，exec 见 masked。
func TestRender_PermissionSlicing(t *testing.T) {
	ctx := context.Background()
	seed(t, "signal", "signal-engine", "spec-s1-"+fmt.Sprint(time.Now().UnixNano()),
		"矛盾：spec demo.severity", "new", "u-real-owner", map[string]any{"kind": "contradiction"})

	yamlSpec := `
title: 权限切片对照
project: spec-project
components:
  - type: signal_list
    title: 全部信号
`
	s, _ := Parse([]byte(yamlSpec))
	pm := semantic.Caller{User: "u-pm", Role: semantic.RolePM, Projects: []string{specProj}}
	if _, err := engine.Render(ctx, pm, s); err != nil {
		t.Fatalf("render pm: %v", err)
	}
	htmlPM, _ := engine.Render(ctx, pm, s)
	if !strings.Contains(htmlPM, "u-real-owner") {
		t.Fatal("pm render must show real owner")
	}
	exec := semantic.Caller{User: "u-exec", Role: semantic.RoleExec}
	htmlExec, err := engine.Render(ctx, exec, s)
	if err != nil {
		t.Fatalf("render exec: %v", err)
	}
	if !strings.Contains(htmlExec, "masked") || strings.Contains(htmlExec, "u-real-owner") {
		t.Fatal("exec render must mask owner (C6 切片)")
	}
}

// D3（契约侧）：渲染 HTML 具备前端两页需要的最小数据面（信号 kind/status 可见）。
func TestRender_DataSurfaceForFrontend(t *testing.T) {
	ctx := context.Background()
	yamlSpec := `
title: 数据面
project: spec-project
components:
  - type: signal_list
    title: 全部信号
`
	s, _ := Parse([]byte(yamlSpec))
	pm := semantic.Caller{User: "u-pm", Role: semantic.RolePM, Projects: []string{specProj}}
	html, err := engine.Render(ctx, pm, s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, "[contradiction]") {
		t.Fatal("signal rows must expose kind (frontend data surface)")
	}
}

// D4（M7 取舍 1）：Spec 文件是唯一真相源。期望值直接来自 specs/iteration-risk-overview.yaml。
func TestLoad_GitManagedSpecFile(t *testing.T) {
	path := "../../specs/iteration-risk-overview.yaml"
	s, err := Load(path)
	if err != nil {
		t.Fatalf("load %s: %v", path, err)
	}
	if s.Title != "项目 Alpha 迭代风险总览" || s.Project != "project-alpha" {
		t.Fatalf("spec header drifted from file: %+v", s)
	}
	if len(s.Components) != 3 || s.Components[1].Kind != "contradiction" {
		t.Fatalf("spec components drifted from file: %+v", s.Components)
	}
	if err := engine.Validate(s); err != nil {
		t.Fatalf("committed spec must validate: %v", err)
	}
	if _, err := Load(path + ".missing"); err == nil {
		t.Fatal("missing spec file must fail loudly (no silent fallback)")
	}
}
