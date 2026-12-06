// semanticd 是 M3 语义层服务：唯一查询出口。身份经 header 注入（v0，DEC 假设 D1），
// 解析统一走 semantic.CallerFromRequest（docs/api.md 契约）。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

func main() {
	addr := flag.String("addr", ":8082", "监听地址")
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
	eng := semantic.NewEngine(store)
	_ = eng.RegisterMetric(semantic.Metric{
		Name: "risks_open_s0s1", EntityType: "risk", Statuses: []string{"open"},
		ExtSeverity: []string{"S0", "S1"}, Description: "开放的高/严重风险数",
	})

	// 缺省角色取最小权限 PM（无 header + 无白名单 = 零可见），避免身份缺失时越权。
	callerOf := func(r *http.Request) semantic.Caller {
		return semantic.CallerFromRequest(r, semantic.RolePM)
	}

	http.HandleFunc("/api/entities", func(w http.ResponseWriter, r *http.Request) {
		rows, err := eng.Query(r.Context(), callerOf(r), ledger.EntityFilter{
			Project: r.URL.Query().Get("project"), Type: r.URL.Query().Get("type"),
		})
		writeJSON(w, rows, err)
	})
	http.HandleFunc("/api/signals", func(w http.ResponseWriter, r *http.Request) {
		rows, err := eng.Query(r.Context(), callerOf(r), ledger.EntityFilter{
			Project: r.URL.Query().Get("project"), Type: "signal",
		})
		writeJSON(w, rows, err)
	})
	// 实体详情与字段来源回放：复用 Query 的 scope 裁剪，越权返回空结果而非 404（防探测）。
	http.HandleFunc("/api/entity", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		row, err := eng.Detail(r.Context(), callerOf(r), q.Get("id"), q.Get("project"))
		writeJSON(w, row, err)
	})
	http.HandleFunc("/api/provenance", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		rows, err := eng.FieldProvenance(r.Context(), callerOf(r), q.Get("id"), q.Get("project"), q.Get("field"))
		writeJSON(w, rows, err)
	})
	http.HandleFunc("/api/metric", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		n, err := eng.Aggregate(r.Context(), callerOf(r), q.Get("name"), q.Get("project"))
		writeJSON(w, map[string]any{"name": q.Get("name"), "project": q.Get("project"), "count": n}, err)
	})
	http.HandleFunc("/api/metrics", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"metrics": eng.RegisteredMetrics()}, nil)
	})
	// 个人层访问日志：只允许 subject 本人查（C6 ⑤）；他人请求 403，不泄漏存在性。
	http.HandleFunc("/api/access-log", func(w http.ResponseWriter, r *http.Request) {
		rows, err := eng.PersonalAccessFor(r.Context(), callerOf(r), r.URL.Query().Get("subject"))
		if err == semantic.ErrForbidden {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		writeJSON(w, rows, err)
	})
	http.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	log.Printf("semanticd listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

func writeJSON(w http.ResponseWriter, v any, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
