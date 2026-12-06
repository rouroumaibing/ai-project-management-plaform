// signald 是 M4 信号引擎服务：/api/scan 矛盾扫描、/api/staleness 盲区信号、/api/process-facts 过程事实。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/signal"
)

func main() {
	addr := flag.String("addr", ":8083", "监听地址")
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
	eng := signal.NewEngine(store)

	http.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		project := r.URL.Query().Get("project")
		ids, err := eng.Scan(r.Context(), "signald", project)
		writeJSON(w, map[string]any{"created": ids}, err)
	})
	http.HandleFunc("/api/staleness", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		project := r.URL.Query().Get("project")
		var spots []string
		if err := json.NewDecoder(r.Body).Decode(&spots); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ids, err := eng.DetectStaleness(r.Context(), "signald", project, spots)
		writeJSON(w, map[string]any{"created": ids}, err)
	})
	http.HandleFunc("/api/process-facts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		project := r.URL.Query().Get("project")
		ids, err := eng.DetectProcessFacts(r.Context(), "signald", project)
		writeJSON(w, map[string]any{"created": ids}, err)
	})
	http.HandleFunc("/api/confirm", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		id, err := eng.ConfirmSignal(r.Context(), "pm", q.Get("id"), q.Get("as"))
		writeJSON(w, map[string]any{"risk_id": id}, err)
	})
	http.HandleFunc("/api/triage", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		err := eng.TriageSignal(r.Context(), "pm", r.URL.Query().Get("id"))
		writeJSON(w, map[string]any{"ok": err == nil}, err)
	})
	http.HandleFunc("/api/dismiss", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		err := eng.DismissSignal(r.Context(), "pm", q.Get("id"), q.Get("reason"), q.Get("note"))
		writeJSON(w, map[string]any{"ok": err == nil}, err)
	})
	http.HandleFunc("/api/freeze", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		err := eng.FreezeSignal(r.Context(), "pm", q.Get("id"), q.Get("source"))
		writeJSON(w, map[string]any{"ok": err == nil}, err)
	})
	http.HandleFunc("/api/resume", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		err := eng.ResumeSignal(r.Context(), "pm", r.URL.Query().Get("id"))
		writeJSON(w, map[string]any{"ok": err == nil}, err)
	})
	http.HandleFunc("/api/resume-stale", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var sources []string
		if err := json.NewDecoder(r.Body).Decode(&sources); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		n, err := eng.ResumeStaleSignals(r.Context(), "pm", r.URL.Query().Get("project"), sources)
		writeJSON(w, map[string]any{"resumed": n}, err)
	})
	http.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	log.Printf("signald listening on %s", *addr)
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
