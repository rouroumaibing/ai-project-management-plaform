// dashboardd 是 M7 看板服务：纯 API 网关（身份校验 + 语义层/connector/auth 反代 + Spec SSR）。
// 前后端分离：静态前端独立于 frontend/（Vite 工程），本服务不再托管任何静态文件。
// 外部身份来自浏览器会话 Cookie 或 MCP/CLI 的 Bearer token；网关验证后 strip 伪造头并注入可信 Caller。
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
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/auth"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/spec"
)

func main() {
	addr := flag.String("addr", ":8086", "监听地址")
	semanticAddr := flag.String("semantic", "http://127.0.0.1:8082", "语义层地址（MCP 出口白名单核对对象）")
	connectorAddr := flag.String("connector", "http://127.0.0.1:8081", "connector 服务地址（盲区横幅数据源）")
	actionAddr := flag.String("action", "http://127.0.0.1:8084", "动作层服务地址（偏差/触达/审批）")
	signalAddr := flag.String("signal", "http://127.0.0.1:8083", "信号引擎地址（分诊/冻结/恢复）")
	authAddr := flag.String("auth", "http://127.0.0.1:8087", "身份服务地址（凭证→身份）")
	specPath := flag.String("spec", "specs/iteration-risk-overview.yaml", "看板 Spec 路径（Git 管理的 YAML，唯一真相源）")
	specName := flag.String("spec-name", "default", "默认 Spec 名称（部署期显式选择，注册顺序不改变默认）")
	specExtra := flag.String("spec-extra", "", "附加 Spec（name=path，逗号分隔；只注册不设为默认）")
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
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	sem := semantic.NewEngine(store)
	_ = sem.RegisterMetric(semantic.Metric{
		Name: "risks_open_s0s1", EntityType: "risk", Statuses: []string{"open"},
		ExtSeverity: []string{"S0", "S1"}, Description: "开放的高/严重风险数",
	})
	specEng := spec.NewEngine(store, sem)
	registry := spec.NewRegistry(specEng)

	// 启动期加载 + 校验所有 Spec（Git 文件唯一真相源；语法/指标错误 fail-fast，不产半渲染页）。
	// 部署≠发布：附加 Spec 即使校验通过也不会自动成为默认，必须显式 -spec-name 指定。
	name := strings.TrimSpace(*specName)
	if name == "" {
		log.Fatal("spec-name required")
	}
	toRegister := map[string]string{name: *specPath}
	for _, entry := range strings.Split(*specExtra, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			log.Fatalf("invalid -spec-extra entry %q (want name=path)", entry)
		}
		toRegister[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	for n, path := range toRegister {
		s, err := spec.Load(path)
		if err != nil {
			log.Fatalf("load spec %s: %v", path, err)
		}
		if err := registry.RegisterSpec(ctx, n, s); err != nil {
			log.Fatalf("register spec %s: %v", n, err)
		}
	}
	if err := registry.SetDefaultSpec(name); err != nil {
		log.Fatalf("set default spec: %v", err)
	}

	withAuth := authenticate(*authAddr, &http.Client{Timeout: 3 * time.Second})

	// Spec 服务端渲染入口（默认 Spec → HTML；缓存键含 spec/scope/freshness，权限切片随可信身份）
	http.Handle("/render", cors(*corsOrigins, withAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		html, err := registry.RenderDefault(r.Context(), semantic.CallerFromRequest(r, semantic.RolePM))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
	}))))

	// Spec 注册表元数据（只读）：设置页展示当前默认与已注册版本；切换默认是部署期显式动作。
	http.Handle("/api/specs", cors(*corsOrigins, withAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		spec.WriteRegistry(w, registry)
	}))))
	// /api/* 反代到语义层（唯一出口纪律：dashboardd 不直接查库渲染 API）
	semURL, err := url.Parse(*semanticAddr)
	if err != nil {
		log.Fatalf("semantic addr: %v", err)
	}
	http.Handle("/api/", cors(*corsOrigins, withAuth(httputil.NewSingleHostReverseProxy(semURL))))
	// /connect/* 反代到 connector 服务（盲区横幅）
	connURL, err := url.Parse(*connectorAddr)
	if err != nil {
		log.Fatalf("connector addr: %v", err)
	}
	http.Handle("/connect/", cors(*corsOrigins, withAuth(http.StripPrefix("/connect", httputil.NewSingleHostReverseProxy(connURL)))))
	// /action/* 反代动作层：写操作同样经可信身份注入；执行门在 actiond 服务端，前端无法绕过。
	actURL, err := url.Parse(*actionAddr)
	if err != nil {
		log.Fatalf("action addr: %v", err)
	}
	actProxy := httputil.NewSingleHostReverseProxy(actURL)
	http.Handle("/action/", cors(*corsOrigins, withAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// actiond 的路由前缀是 /api；网关对外暴露 /action，必须显式映射，不能只 StripPrefix。
		r.URL.Path = "/api" + strings.TrimPrefix(r.URL.Path, "/action")
		actProxy.ServeHTTP(w, r)
	}))))

	// /signal/* 反代信号引擎：分诊写操作经可信身份注入；状态机在 signald 服务端执行。
	sigURL, err := url.Parse(*signalAddr)
	if err != nil {
		log.Fatalf("signal addr: %v", err)
	}
	sigProxy := httputil.NewSingleHostReverseProxy(sigURL)
	http.Handle("/signal/", cors(*corsOrigins, withAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/api" + strings.TrimPrefix(r.URL.Path, "/signal")
		sigProxy.ServeHTTP(w, r)
	}))))
	// /auth/* 反代身份服务：whoami 自身校验 Bearer，网关不再加一层认证。
	authURL, err := url.Parse(*authAddr)
	if err != nil {
		log.Fatalf("auth addr: %v", err)
	}
	http.Handle("/auth/", cors(*corsOrigins, httputil.NewSingleHostReverseProxy(authURL)))

	// 探活（前端/编排独立部署后不再能以「首页 200」判活）
	http.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	log.Printf("dashboardd listening on %s (semantic=%s, action=%s, signal=%s, auth=%s, spec=%s, default=%s, cors=%s)",
		*addr, *semanticAddr, *actionAddr, *signalAddr, *authAddr, *specPath, registry.DefaultName(), *corsOrigins)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

// authenticate 把浏览器的 Bearer token 换成身份，删除前端送来的 X-Caller-* 后注入可信 header。
// semanticd 只监听内网并信任网关；这条 strip 是整条归因链的信任边界（C7 纪律 3）。
func authenticate(authBase string, client *http.Client) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var id auth.Identity
			var err error
			if token := auth.BearerToken(r); token != "" {
				// MCP / CLI：个人 token，不走浏览器 Cookie。
				id, err = auth.AuthenticateRemote(r.Context(), client, authBase, token)
			} else if session := auth.SessionFromRequest(r); session != "" {
				// 第一方 Web：HttpOnly 会话 Cookie，前端永远接触不到凭证。
				id, err = auth.AuthenticateSessionRemote(r.Context(), client, authBase, session)
			} else {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if err != nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			for _, h := range []string{
				semantic.HeaderCallerUser, semantic.HeaderCallerRole, semantic.HeaderCallerProjects, semantic.HeaderCallerGroups,
			} {
				r.Header.Del(h)
			}
			r.Header.Set(semantic.HeaderCallerUser, id.User)
			r.Header.Set(semantic.HeaderCallerRole, id.Role)
			r.Header.Set(semantic.HeaderCallerProjects, strings.Join(id.Projects, ","))
			r.Header.Set(semantic.HeaderCallerGroups, strings.Join(id.Groups, ","))
			next.ServeHTTP(w, r)
		})
	}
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
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, X-Caller-User, X-Caller-Role, X-Caller-Projects, X-Caller-Groups, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
