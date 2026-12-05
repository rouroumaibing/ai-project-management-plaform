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

	// 服务端渲染入口（Spec → HTML；权限切片随 header 调用者）
	http.Handle("/render", cors(*corsOrigins, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// v0 内置示例 Spec；M1 起 Spec 经 Git 管理
		html, err := specEng.Render(r.Context(), callerOf(r), sampleSpec())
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

	log.Printf("dashboardd listening on %s (semantic=%s, cors=%s)", *addr, *semanticAddr, *corsOrigins)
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

func callerOf(r *http.Request) semantic.Caller {
	role := r.Header.Get("X-Caller-Role")
	if role == "" {
		role = semantic.RolePM
	}
	projects := []string{}
	if p := r.URL.Query().Get("project"); p != "" {
		projects = append(projects, p)
	}
	return semantic.Caller{User: r.Header.Get("X-Caller-User"), Role: role, Projects: projects}
}

func sampleSpec() spec.Spec {
	s, err := spec.Parse([]byte(`
title: 项目 Alpha 风险总览
project: project-alpha
components:
  - type: metric_card
    title: 开放高风险（S0/S1）
    metric: risks_open_s0s1
  - type: signal_list
    title: 全部信号
`))
	if err != nil {
		panic(err) // 内置 Spec 编译期可控
	}
	return s
}
