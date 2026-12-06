// connectord 是 M2 connector 服务：-once 模式同步后退出；服务模式暴露 /sync /blindspots。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/connector"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

func main() {
	fixtures := flag.String("fixtures", "fixtures/project-alpha", "fixture 目录")
	identities := flag.String("identities", "fixtures/project-alpha/identities.json", "身份映射 fixture")
	once := flag.Bool("once", false, "同步全部来源后退出")
	addr := flag.String("addr", ":8081", "服务模式监听地址")
	staleAfter := flag.Duration("stale-after", connector.SyncDeadline(), "盲区阈值")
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

	// fixture 目录内全部 *.json（除 identities）作为来源
	matches, err := filepath.Glob(filepath.Join(*fixtures, "*.json"))
	if err != nil {
		log.Fatalf("glob: %v", err)
	}
	var sources []connector.Source
	if connector.MailEnabled() {
		mail, err := connector.NewMailSourceFromEnv(os.Getenv)
		if err != nil {
			log.Fatalf("mail metadata connector: %v", err)
		}
		sources = append(sources, mail)
	}
	for _, m := range matches {
		if filepath.Base(m) == filepath.Base(*identities) {
			continue
		}
		sources = append(sources, connector.NewFixtureSource(m))
	}
	if len(sources) == 0 {
		log.Fatalf("no fixture sources in %s", *fixtures)
	}
	sy := connector.NewSyncer(store, *staleAfter, sources...)
	if err := sy.LoadIdentities(ctx, "connectord", *identities); err != nil {
		log.Fatalf("identities: %v", err)
	}

	if *once {
		for _, src := range sources {
			sum, err := sy.SyncWithCursor(ctx, "connectord", src.DisplayName())
			if err != nil {
				log.Fatalf("sync %s: %v", src.DisplayName(), err)
			}
			b, _ := json.Marshal(sum)
			fmt.Println(string(b))
		}
		return
	}

	http.HandleFunc("/sync", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		out := map[string]*connector.SyncSummary{}
		for _, src := range sources {
			sum, err := sy.SyncWithCursor(r.Context(), "connectord", src.DisplayName())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			out[src.DisplayName()] = sum
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	http.HandleFunc("/blindspots", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"blind_spots": sy.ListBlindSpots()})
	})
	http.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	log.Printf("connectord listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}
