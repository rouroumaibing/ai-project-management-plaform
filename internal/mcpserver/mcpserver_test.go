package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

// E-M1..M3（期望值来源：m6-mcp.md 契约 §2/§5/§6 + 探针 P3 实证）。

var (
	ledgerStore *ledger.Store
	sem         *semantic.Engine
	caller      = semantic.Caller{User: "mcp-agent", Role: semantic.RolePM, Projects: []string{mcpProj}}
)

const mcpProj = "mcp-project"

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mcpserver tests: %v\n", err)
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

func seed(t *testing.T, source, ref, title, severity string) {
	t.Helper()
	_, err := ledgerStore.CreateEntity(context.Background(), "test", ledger.Entity{
		Type: "risk", Title: title, Status: "open", Trust: "confirmed",
		Owner: "u-owner", ScopeProject: mcpProj, SourceSystem: source, SourceRef: ref,
		Ext: map[string]any{"severity": severity},
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// roundtrip 通过 InMemoryTransports 调用工具（探针 P3 的模式）。
func roundtrip(t *testing.T, srv *mcp.Server, name string, args map[string]any) json.RawMessage {
	t.Helper()
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, serverT) }() // Run 阻塞 → goroutine（探针 P3 踩坑）
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("no content for %s", name)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content type %T, want TextContent", res.Content[0])
	}
	return json.RawMessage(tc.Text)
}

// M1：aggregate_metric 经 MCP 与语义层直调同参结果一致（三方一致 gate）。
func TestAggregateMetric_MatchesSemanticDirect(t *testing.T) {
	ctx := context.Background()
	seed(t, "tracker", "M1a-"+fmt.Sprint(time.Now().UnixNano()), "mcp risk one", "S0")
	seed(t, "tracker", "M1b-"+fmt.Sprint(time.Now().UnixNano()), "mcp risk two", "S2")

	want, err := sem.Aggregate(ctx, caller, "risks_open_s0s1", mcpProj)
	if err != nil {
		t.Fatalf("direct: %v", err)
	}
	if want < 1 {
		t.Fatalf("seed produced %d matching risks, want >=1", want)
	}
	srv := NewServer(Deps{Store: ledgerStore, Semantic: sem, Caller: caller, Freshness: func(string) string { return "fresh" }})
	raw := roundtrip(t, srv, "aggregate_metric", map[string]any{"name": "risks_open_s0s1", "project": mcpProj})
	var out AggregateOut
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	if out.Count != want {
		t.Fatalf("mcp count = %d, semantic direct = %d (must match)", out.Count, want)
	}
	if out.Freshness != "fresh" {
		t.Fatalf("freshness = %q, want fresh", out.Freshness)
	}
}

// M2：get_entities 字段级 untrusted 标注（title=true，其余缺省 false）+ freshness 标记。
func TestGetEntities_UntrustedAnnotation(t *testing.T) {
	srv := NewServer(Deps{Store: ledgerStore, Semantic: sem, Caller: caller, Freshness: func(string) string { return "stale:tracker" }})
	raw := roundtrip(t, srv, "get_entities", map[string]any{"project": mcpProj, "type": "risk"})
	var out EntitiesOut
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out.Entities) == 0 {
		t.Fatal("want entities")
	}
	for _, e := range out.Entities {
		if !e.Untrusted["title"] {
			t.Fatalf("title must be untrusted: %+v", e.Untrusted)
		}
		if e.Untrusted["status"] {
			t.Fatalf("status must be trusted: %+v", e.Untrusted)
		}
	}
	if out.Freshness != "stale:tracker" {
		t.Fatalf("freshness = %q", out.Freshness)
	}
}

// M3：写工具注册位存在但关闭（工具列表无 submit_update）。
func TestWriteTools_Disabled(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(Deps{Store: ledgerStore, Semantic: sem, Caller: caller})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, serverT) }()
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	lr, err := cs.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range lr.Tools {
		if tool.Name == "submit_update" {
			t.Fatal("write tool must be disabled in v0")
		}
	}
	names := map[string]bool{}
	for _, tool := range lr.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"aggregate_metric", "get_entities", "get_signals"} {
		if !names[want] {
			t.Fatalf("tool %s missing from list", want)
		}
	}
}
