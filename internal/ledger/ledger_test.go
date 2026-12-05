package ledger

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// 测试前提：`make db-up` 启动 PG（见 docker-compose.yml）。
// DSN 全部经环境变量注入（LEDGER_DSN / LEDGER_APP_DSN，见 config.go），
// 代码零 DSN 字面量；本地缺省值由 Makefile（infra 层）提供。

var (
	store *Store
	cfg   Config
)

func TestMain(m *testing.M) {
	var cfgErr error
	cfg, cfgErr = LoadConfig(os.Getenv)
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "ledger tests: %v\n", cfgErr)
		os.Exit(1)
	}
	ctx := context.Background()
	var err error
	store, err = Open(ctx, cfg.AdminDSN)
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

// sampleEntity 生成各用例隔离的输入（owner/scope 带随机后缀 → 用例间无数据依赖，乱序可跑）。
func sampleEntity(tag string) (Entity, string) {
	suffix := fmt.Sprintf("%s-%d", tag, time.Now().UnixNano())
	return Entity{
		Type:         "risk",
		Title:        "probe risk " + suffix,
		Status:       "open",
		Trust:        "confirmed",
		Owner:        "pm-" + suffix,
		ScopeProject: "proj-" + suffix,
		SourceSystem: "tracker",
		SourceRef:    "ref-" + suffix,
	}, suffix
}

// E2 正向：信封完整写入 → id 返回、审计链 +1、字段历史首行落库。
// 断言期望值来源：m1-ledger.md（create 同时写 audit + history）与探针 P2/P3/P4 实际行为。
func TestCreateEntity_AppendsAuditAndHistory(t *testing.T) {
	ctx := context.Background()
	e, suffix := sampleEntity("e2")
	id, err := store.CreateEntity(ctx, "tester", e)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var audCount, histCount int
	if err := store.pool.QueryRow(ctx,
		"select count(*) from audit_chain where entity_id = $1", id).Scan(&audCount); err != nil {
		t.Fatalf("audit count: %v", err)
	}
	if audCount != 1 {
		t.Fatalf("audit rows for entity = %d, want 1", audCount)
	}
	if err := store.pool.QueryRow(ctx,
		"select count(*) from field_history where entity_id = $1 and field = 'status'", id).Scan(&histCount); err != nil {
		t.Fatalf("history count: %v", err)
	}
	if histCount != 1 {
		t.Fatalf("history rows = %d, want 1", histCount)
	}
	_ = suffix
}

// E3 负向：信封缺必填 → 应用层拒绝，库中零新增（期望值来源：design.md B1「校验由服务层承担」）。
func TestCreateEntity_RejectsIncompleteEnvelope(t *testing.T) {
	ctx := context.Background()
	e, suffix := sampleEntity("e3")
	e.SourceRef = "" // 缺 source_ref（设计文档 B2：来源打点强制必填）
	if _, err := store.CreateEntity(ctx, "tester", e); err == nil {
		t.Fatal("want error for missing source_ref, got nil")
	} else if !strings.Contains(err.Error(), "source_ref") {
		t.Fatalf("error should mention source_ref, got: %v", err)
	}
	e2, _ := sampleEntity("e3b")
	e2.Owner = ""
	if _, err := store.CreateEntity(ctx, "tester", e2); err == nil {
		t.Fatal("want error for missing owner, got nil")
	}
	var n int
	if err := store.pool.QueryRow(ctx,
		"select count(*) from entities where scope_project like 'proj-e3%' and owner like '%"+suffix+"%'").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Fatalf("rejected envelope must not persist rows, got %d", n)
	}
}

// E4 as-of：两次状态更新后，三个时点的值各自正确（期望值来源：探针 P4 实际行为）。
func TestQueryAt_ReturnsPointInTimeValues(t *testing.T) {
	ctx := context.Background()
	e, _ := sampleEntity("e4")
	id, err := store.CreateEntity(ctx, "tester", e)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t0 := time.Now().Add(-time.Second)
	if err := store.UpdateEntityStatus(ctx, "tester", id, "triaged"); err != nil {
		t.Fatalf("update 1: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	t1 := time.Now()
	time.Sleep(20 * time.Millisecond)
	if err := store.UpdateEntityStatus(ctx, "tester", id, "mitigating"); err != nil {
		t.Fatalf("update 2: %v", err)
	}

	cases := []struct {
		name string
		at   time.Time
		want map[string]string
	}{
		{"before-create", t0, nil},
		{"after-first-update", t1, map[string]string{"status": "triaged"}},
	}
	for _, tc := range cases {
		got, err := store.QueryAt(ctx, id, tc.at)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.want == nil {
			if len(got) != 0 {
				t.Fatalf("%s: want empty, got %v", tc.name, got)
			}
			continue
		}
		for k, want := range tc.want {
			if got[k] != want {
				t.Fatalf("%s: field %s = %q, want %q", tc.name, k, got[k], want)
			}
		}
	}
	// 当前值（now）：第二次更新后的值
	got, err := store.QueryAt(ctx, id, time.Now())
	if err != nil {
		t.Fatalf("now: %v", err)
	}
	if got["status"] != "mitigating" {
		t.Fatalf("current status = %q, want mitigating", got["status"])
	}
}

// E5 WORM 权限层：应用角色 UPDATE/DELETE 审计链必须被拒（期望值来源：探针 P2a/P2b 实际行为）。
func TestWorm_AppRoleDeniedUpdateDelete(t *testing.T) {
	ctx := context.Background()
	appPool, err := Open(ctx, cfg.AppDSN)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	defer appPool.Close()

	for _, stmt := range []string{
		"update audit_chain set actor = 'tampered' where seq = (select min(seq) from audit_chain)",
		"delete from audit_chain where seq = (select min(seq) from audit_chain)",
	} {
		if _, err := appPool.pool.Exec(ctx, stmt); err == nil {
			t.Fatalf("app role must be denied: %s", stmt)
		} else if !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("want permission denied, got: %v (stmt: %s)", err, stmt)
		}
	}
}

// E6 篡改检出（硬 gate 子集）：超级用户禁触发器后真实改写审计行 → 哈希链校验必须检出；
// 恢复原 payload 后校验回到通过（用例可重复执行，不污染后续运行）。
// 期望值来源：探针 P3b（超级用户绕过属实）+ P3d（篡改检出 hash_ok=false）。
func TestTamperDetected_ByHashChain(t *testing.T) {
	ctx := context.Background()
	e, _ := sampleEntity("e6")
	id, err := store.CreateEntity(ctx, "tester", e)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var seq int64
	var original string
	if err := store.pool.QueryRow(ctx,
		"select seq, payload::text from audit_chain where entity_id = $1 order by seq limit 1", id,
	).Scan(&seq, &original); err != nil {
		t.Fatalf("fetch audit row: %v", err)
	}

	// 超级用户绕过触发器真实篡改（不 mock：篡改动作本身是用例的一部分）
	bypass := []string{
		"alter table audit_chain disable trigger audit_chain_worm",
		fmt.Sprintf("update audit_chain set payload = '{\"tampered\": true}' where seq = %d", seq),
		"alter table audit_chain enable trigger audit_chain_worm",
	}
	for _, stmt := range bypass {
		if _, err := store.pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("bypass step %q: %v", stmt, err)
		}
	}

	rows, err := store.VerifyAuditChain(ctx)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.Seq == seq {
			found = true
			if r.HashOK {
				t.Fatalf("tampered row seq=%d must fail hash check", seq)
			}
			if !r.PrevOK {
				t.Fatalf("tampered row seq=%d must keep prev link intact", seq)
			}
		}
	}
	if !found {
		t.Fatalf("chain rows for seq=%d not found in verify output (%d rows total)", seq, len(rows))
	}

	// 恢复原 payload → 校验回归通过（保持用例幂等，可重复运行）
	restore := []string{
		"alter table audit_chain disable trigger audit_chain_worm",
		fmt.Sprintf("update audit_chain set payload = '%s'::jsonb where seq = %d", strings.ReplaceAll(original, "'", "''"), seq),
		"alter table audit_chain enable trigger audit_chain_worm",
	}
	for _, stmt := range restore {
		if _, err := store.pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("restore step: %v", err)
		}
	}
	rows, err = store.VerifyAuditChain(ctx)
	if err != nil {
		t.Fatalf("verify after restore: %v", err)
	}
	for _, r := range rows {
		if r.Seq == seq && !r.HashOK {
			t.Fatalf("row seq=%d should pass after restore", seq)
		}
	}
}
