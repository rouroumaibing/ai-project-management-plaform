// mcpd 是 M6 MCP 服务（v0 stdio 传输，DEC 假设 D4）。外部 Agent 的唯一入口。
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/mcpserver"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

func main() {
	role := flag.String("role", semantic.RolePM, "调用者角色（v0 启动参数身份）")
	user := flag.String("user", "external-agent", "调用者标识")
	projects := flag.String("projects", "", "PM 角色可见项目（逗号分隔；dept_lead/exec 留空 = 全量）")
	flag.Parse()

	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx := context.Background()
	store, err := ledger.Open(ctx, cfg.AdminDSN)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	if err := store.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	sem := semantic.NewEngine(store)
	_ = sem.RegisterMetric(semantic.Metric{
		Name: "risks_open_s0s1", EntityType: "risk", Statuses: []string{"open"},
		ExtSeverity: []string{"S0", "S1"}, Description: "开放的高/严重风险数",
	})

	var projectList []string
	if *projects != "" {
		projectList = strings.Split(*projects, ",")
	}
	srv := mcpserver.NewServer(mcpserver.Deps{
		Store: store, Semantic: sem,
		Caller: semantic.Caller{User: *user, Role: *role, Projects: projectList},
	})
	// stdio 传输：外部 agent 标准形态（DEC 假设 D4）
	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Fatalf("mcp run: %v", err)
	}
}
