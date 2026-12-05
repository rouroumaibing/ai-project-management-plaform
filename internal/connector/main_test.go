package connector

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// connector 测试前提：make db-up；DSN 经环境变量注入（与 ledger 包同一纪律）。
var store *ledger.Store

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connector tests: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()
	store, err = ledger.Open(ctx, cfg.AdminDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		os.Exit(1)
	}
	if err := store.Migrate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		store.Close()
		os.Exit(1)
	}
	code := m.Run()
	store.Close()
	os.Exit(code)
}
