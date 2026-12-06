// anchorctl 是 WORM 库外锚定的运维 CLI（plan.md gate #6）：
// -anchor 把当前审计链尾锚定到库外目录，-verify 校验锚点与库内链一致。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

func main() {
	dir := flag.String("dir", "anchors", "库外只追加锚点目录")
	doAnchor := flag.Bool("anchor", false, "把当前链尾写入一个新锚点")
	doVerify := flag.Bool("verify", false, "校验锚点文件链与库内链尾一致")
	dbName := flag.String("database", "", "隔离 PG database（仅测试：在干净链上验证锚定，不碰主库历史证据）")
	flag.Parse()
	if *doAnchor == *doVerify {
		log.Fatal("choose exactly one of -anchor or -verify")
	}
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx := context.Background()
	dsn := cfg.AdminDSN
	if *dbName != "" {
		for _, r := range *dbName {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				log.Fatalf("invalid database name %q", *dbName)
			}
		}
		base, err := ledger.Open(ctx, cfg.AdminDSN)
		if err != nil {
			log.Fatalf("open base: %v", err)
		}
		var exists bool
		if err := base.Pool().QueryRow(ctx,
			"select exists(select 1 from pg_database where datname = $1)", *dbName).Scan(&exists); err != nil {
			base.Close()
			log.Fatalf("check database: %v", err)
		}
		if !exists {
			if _, err := base.Pool().Exec(ctx, "create database "+*dbName); err != nil {
				base.Close()
				log.Fatalf("create database: %v", err)
			}
		}
		base.Close()
		u, err := url.Parse(dsn)
		if err != nil {
			log.Fatalf("parse dsn: %v", err)
		}
		u.Path = "/" + *dbName
		dsn = u.String()
	}
	store, err := ledger.Open(ctx, dsn)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	if *dbName != "" { // 隔离库没有业务写入：补一条 bootstrap 审计事件，才能锚定真实链尾
		var n int64
		if err := store.Pool().QueryRow(ctx, "select count(*) from audit_chain").Scan(&n); err != nil {
			log.Fatalf("count chain: %v", err)
		}
		if n == 0 {
			if err := store.AppendAuditEvent(ctx, "anchorctl", "bootstrap", "", `{}`); err != nil {
				log.Fatalf("bootstrap audit: %v", err)
			}
		}
	}

	var out any
	if *doAnchor {
		a, err := store.AnchorChain(ctx, *dir)
		if err != nil {
			log.Fatalf("anchor: %v", err)
		}
		out = a
	} else {
		v, err := store.VerifyAnchor(ctx, *dir)
		if err != nil {
			log.Fatalf("verify: %v", err)
		}
		if !v.OK {
			fmt.Fprintf(os.Stderr, "ANCHOR VERIFY FAIL: %s\n", v.Detail)
			os.Exit(1)
		}
		out = v
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
