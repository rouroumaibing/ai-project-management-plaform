// semanticd 是 M3 语义层服务：唯一查询出口。身份经 header 注入（v0，DEC 假设 D1）。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"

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

	callerOf := func(r *http.Request) semantic.Caller {
		projects := []string{}
		if p := r.Header.Get("X-Caller-Projects"); p != "" {
			projects = strings.Split(p, ",")
		}
		return semantic.Caller{
			User:     r.Header.Get("X-Caller-User"),
			Role:     r.Header.Get("X-Caller-Role"),
			Projects: projects,
		}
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
	http.HandleFunc("/api/metric", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		n, err := eng.Aggregate(r.Context(), callerOf(r), q.Get("name"), q.Get("project"))
		writeJSON(w, map[string]any{"name": q.Get("name"), "project": q.Get("project"), "count": n}, err)
	})
	http.HandleFunc("/api/metrics", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"metrics": eng.RegisteredMetrics()}, nil)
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
