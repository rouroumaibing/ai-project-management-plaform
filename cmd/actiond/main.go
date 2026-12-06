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

	// 身份只取网关注入的可信头（网关已 strip 前端伪造头）；缺省为服务账号，不提权。
	actorOf := func(r *http.Request) string {
		if u := r.Header.Get("X-Caller-User"); u != "" {
			return u
		}
		return "actiond"
	}
	// 平台不内嵌任何外部发送通道；只有显式 AIPM_TOUCH_SENDER=log 才注入日志通道（无外部副作用）。
	var sender action.Sender
	if os.Getenv("AIPM_TOUCH_SENDER") == "log" {
		sender = func(_ context.Context, tp action.Touchpoint) error {
			log.Printf("real touch (log sender) tp=%d recipient=%s level=%s contaminated=%v",
				tp.ID, tp.Recipient, tp.Level, tp.Contaminated)
			return nil
		}
	}

	http.HandleFunc("/api/evaluate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		created, open, err := eng.EvaluateRules(r.Context(), actorOf(r), r.URL.Query().Get("project"))
		writeJSON(w, map[string]any{"created": created, "open": open}, err)
	})
	http.HandleFunc("/api/dispatch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		tps, err := eng.DispatchShadow(r.Context(), actorOf(r), q.Get("project"), q.Get("source"))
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
		if err := eng.Transition(r.Context(), actorOf(r), id, q.Get("to")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"ok": true}, nil)
	})
	// 真实触达：计划 / 审批 / 分发三段分离，默认执行门关闭且无 sender（双默认拒绝）。
	http.HandleFunc("/api/plan-real", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		tps, err := eng.PlanReal(r.Context(), actorOf(r), q.Get("project"), q.Get("source"))
		writeJSON(w, map[string]any{"touchpoints": tps}, err)
	})
	http.HandleFunc("/api/approve", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		tpID, err := strconv.ParseInt(q.Get("id"), 10, 64)
		if err != nil || tpID <= 0 {
			http.Error(w, "invalid touchpoint id", http.StatusBadRequest)
			return
		}
		err = eng.RecordApproval(r.Context(), actorOf(r), tpID, q.Get("decision"), q.Get("reason"), q.Get("correlation"))
		writeJSON(w, map[string]any{"ok": err == nil}, err)
	})
	http.HandleFunc("/api/dispatch-approved", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if sender == nil {
			http.Error(w, "no sender configured: set AIPM_TOUCH_SENDER=log", http.StatusBadRequest)
			return
		}
		n, err := eng.DispatchApproved(r.Context(), actorOf(r), r.URL.Query().Get("correlation"), sender)
		writeJSON(w, map[string]any{"sent": n}, err)
	})
	http.HandleFunc("/api/effects", func(w http.ResponseWriter, r *http.Request) {
		effects, err := actStore.EffectsFor(r.Context(), r.URL.Query().Get("project"))
		writeJSON(w, map[string]any{"effects": effects}, err)
	})
	http.HandleFunc("/api/actionable-rate", func(w http.ResponseWriter, r *http.Request) {
		rate, err := eng.ActionableRateReport(r.Context(), r.URL.Query().Get("project"))
		writeJSON(w, rate, err)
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
