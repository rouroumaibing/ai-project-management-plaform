// actiond 是 M5 动作层服务：规则评估、偏差状态机、影子触达（v0 零真实发送）。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/action"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

func main() {
	addr := flag.String("addr", ":8084", "监听地址")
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
	actStore := action.NewStore(store.Pool())
	if err := actStore.Migrate(ctx); err != nil {
		log.Fatalf("migrate action: %v", err)
	}
	eng := action.NewEngine(actStore, store, nil)

	http.HandleFunc("/api/evaluate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		created, open, err := eng.EvaluateRules(r.Context(), "actiond", r.URL.Query().Get("project"))
		writeJSON(w, map[string]any{"created": created, "open": open}, err)
	})
	http.HandleFunc("/api/dispatch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		tps, err := eng.DispatchShadow(r.Context(), "actiond", q.Get("project"), q.Get("source"))
		writeJSON(w, map[string]any{"touchpoints": tps}, err)
	})
	http.HandleFunc("/api/touchpoints", func(w http.ResponseWriter, r *http.Request) {
		limit := 50
		if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
			limit = l
		}
		tps, err := eng.ListTouchpoints(r.Context(), r.URL.Query().Get("project"), limit)
		writeJSON(w, map[string]any{"touchpoints": tps}, err)
	})
	http.HandleFunc("/api/transition", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		id, _ := strconv.ParseInt(q.Get("id"), 10, 64)
		if err := eng.Transition(r.Context(), "pm", id, q.Get("to")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"ok": true}, nil)
	})
	http.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	log.Printf("actiond listening on %s", *addr)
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
