// mcpd 是 M6 MCP 服务（v0 stdio 传输，DEC 假设 D4）。外部 Agent 的唯一入口。
// 身份来自实例自己的 .env 凭证，经平台 authd 交换所得（plan.md gate #7：禁止共享凭据）。
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/auth"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/mcpserver"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

func main() {
	envPath := flag.String("env", "cmd/mcpd/.env", "实例凭证文件（.env，不入库；模板见 .env.example）")
	flag.Parse()

	env, err := loadEnv(*envPath)
	if err != nil {
		log.Fatalf("credential file: %v (copy cmd/mcpd/.env.example and fill AIPM_MCP_TOKEN)", err)
	}
	token := env["AIPM_MCP_TOKEN"]
	if strings.TrimSpace(token) == "" {
		log.Fatalf("AIPM_MCP_TOKEN missing in %s — one credential per agent instance (gate #7)", *envPath)
	}
	authBase := env["AIPM_AUTH_URL"]
	if authBase == "" {
		authBase = "http://127.0.0.1:8087"
	}

	ctx := context.Background()
	client := &http.Client{Timeout: 3 * time.Second}
	id, err := auth.AuthenticateRemote(ctx, client, authBase, token)
	if err != nil {
		log.Fatalf("identity login failed: %v (check AIPM_MCP_TOKEN in %s)", err, *envPath)
	}

	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	store, err := ledger.Open(ctx, cfg.AdminDSN)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	sem := semantic.NewEngine(store)
	_ = sem.RegisterMetric(semantic.Metric{
		Name: "risks_open_s0s1", EntityType: "risk", Statuses: []string{"open"},
		ExtSeverity: []string{"S0", "S1"}, Description: "开放的高/严重风险数",
	})

	srv := mcpserver.NewServer(mcpserver.Deps{
		Store: store, Semantic: sem,
		Caller: semantic.Caller{User: id.User, Role: id.Role, Projects: id.Projects},
	})
	log.Printf("mcpd: authenticated as %s (%s), stdio transport starting", id.User, id.Role)
	// stdio 传输：外部 agent 标准形态（DEC 假设 D4）
	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Fatalf("mcp run: %v", err)
	}
}

// loadEnv 读取极简 KEY=VALUE 凭证文件（stdlib，不引第三方依赖）：跳过空行与注释，
// 值两侧的引号会被去掉。凭证只用于 auth 交换，不参与业务查询。
func loadEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("invalid line: %q", line)
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out, sc.Err()
}
