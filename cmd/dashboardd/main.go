// dashboardd 是 M7 看板服务：纯 API 网关（语义层 / connector 反代 + Spec SSR）。
// 前后端分离：静态前端独立于 frontend/（Vite 工程），本服务不再托管任何静态文件。
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/spec"
)

func main() {
	addr := flag.String("addr", ":8086", "监听地址")
	semanticAddr := flag.String("semantic", "http://127.0.0.1:8082", "语义层地址（MCP 出口白名单核对对象）")
	connectorAddr := flag.String("connector", "http://127.0.0.1:8081", "connector 服务地址（盲区横幅数据源）")
	specPath := flag.String("spec", "specs/iteration-risk-overview.yaml", "看板 Spec 路径（Git 管理的 YAML，唯一真相源）")
	corsOrigins := flag.String("cors-origins", "http://localhost:5173,http://127.0.0.1:5173",
		"允许跨源的浏览器端 origin（逗号分隔；前端独立部署时注入生产 origin）")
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
	specEng := spec.NewEngine(store, sem)

	// Spec 启动时一次性加载 + 校验（Git 文件唯一真相源；语法/指标引用错误 fail-fast，不产半渲染页）。
	board, err := spec.Load(*specPath)
	if err != nil {
		log.Fatalf("load spec: %v", err)
	}
	if err := specEng.Validate(board); err != nil {
		log.Fatalf("validate spec %s: %v", *specPath, err)
	}

	// 服务端渲染入口（Spec → HTML；权限切片随 header 调用者）
	http.Handle("/render", cors(*corsOrigins, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		html, err := specEng.Render(r.Context(), semantic.CallerFromRequest(r, semantic.RolePM), board)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
	})))

	// /api/* 反代到语义层（唯一出口纪律：dashboardd 不直接查库渲染 API）
	semURL, err := url.Parse(*semanticAddr)
	if err != nil {
		log.Fatalf("semantic addr: %v", err)
	}
	http.Handle("/api/", cors(*corsOrigins, httputil.NewSingleHostReverseProxy(semURL)))
	// /connect/* 反代到 connector 服务（盲区横幅）
	connURL, err := url.Parse(*connectorAddr)
	if err != nil {
		log.Fatalf("connector addr: %v", err)
	}
	http.Handle("/connect/", cors(*corsOrigins, http.StripPrefix("/connect", httputil.NewSingleHostReverseProxy(connURL))))

	// 探活（前端/编排独立部署后不再能以「首页 200」判活）
	http.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	log.Printf("dashboardd listening on %s (semantic=%s, spec=%s, cors=%s)", *addr, *semanticAddr, *specPath, *corsOrigins)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

// cors 为浏览器面路由注入跨源头；前端 dev 经 Vite proxy 同源访问时此中间件为透传。
func cors(allowed string, next http.Handler) http.Handler {
	origins := map[string]bool{}
	for _, o := range strings.Split(allowed, ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins[o] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && origins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "X-Caller-User, X-Caller-Role, X-Caller-Projects, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
