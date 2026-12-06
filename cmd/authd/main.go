// authd 是平台身份服务：唯一职责是「凭证 token → 身份」，供网关与 MCP 共用。
// 明文 token 只在启动期从 secret 文件读入并立即哈希落库；进程内存不保存明文清单。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/auth"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

func main() {
	addr := flag.String("addr", ":8087", "监听地址")
	usersPath := flag.String("users", "fixtures/auth-users.json",
		"用户凭证 JSON 文件（dev fixture；生产挂载 secret 文件覆盖，禁止入库真实凭证）")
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
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	n, err := auth.SeedUsers(ctx, store.Pool(), *usersPath)
	if err != nil {
		log.Fatalf("seed users: %v", err)
	}
	log.Printf("authd: seeded %d users from %s", n, *usersPath)

	// 第一方 Web 登录：账号密码 → 服务端会话 Cookie；网关与 MCP 的 Bearer 链路保持不变。
	registerSessionRoutes(http.DefaultServeMux, store.Pool())

	http.HandleFunc("/auth/whoami", func(w http.ResponseWriter, r *http.Request) {
		id, err := auth.Authenticate(r.Context(), store.Pool(), auth.BearerToken(r))
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(id)
	})
	http.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	log.Printf("authd listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}
