package ledger

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// E-AN1..AN3：库外锚定（design.md B6 ④ / plan.md gate #6）。
// 期望值来源：DB 链尾 seq/hash 与锚点文件内容必须一致；篡改任一侧必须被检出。
// 隔离：dev 主库因 WORM 篡改探针留有断链（历史证据），锚定必须拒绝；
// 因此每个用例在独立 PG schema 中跑，避免把探针痕迹当成产品缺陷或反过来放宽断言。

func isolatedStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	db := fmt.Sprintf("anchor_it_%d", time.Now().UnixNano())
	if _, err := store.pool.Exec(ctx, "create database "+db); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(cfg.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + db
	s, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		s.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.Close()
		_, _ = store.pool.Exec(context.Background(), "drop database "+db+" with (force)")
	})
	return s
}

func seedAnchorEntity(t *testing.T, s *Store) {
	t.Helper()
	_, err := s.CreateEntity(context.Background(), "t-anchor", Entity{
		Type: "risk", Title: "anchor " + fmt.Sprint(time.Now().UnixNano()),
		Status: "open", Trust: "confirmed", Owner: "u-anchor", ScopeProject: "project-anchor",
		SourceSystem: "fixture", SourceRef: "anchor-test",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnchor_MatchesDBAndIdempotent(t *testing.T) {
	ctx := context.Background()
	s := isolatedStore(t)
	dir := t.TempDir()
	seedAnchorEntity(t, s)
	a, err := s.AnchorChain(ctx, dir)
	if err != nil {
		t.Fatalf("anchor: %v", err)
	}
	if a.Seq == 0 || len(a.HeadHash) != 64 || len(a.FileHash) != 64 {
		t.Fatalf("bad anchor: %+v", a)
	}
	v, err := s.VerifyAnchor(ctx, dir)
	if err != nil || !v.OK {
		t.Fatalf("verify should pass: %+v err=%v", v, err)
	}
	again, err := s.AnchorChain(ctx, dir)
	if err != nil || again.Seq != a.Seq || again.FileHash != a.FileHash {
		t.Fatalf("anchoring same head must be idempotent: %+v vs %+v err=%v", again, a, err)
	}
}

func TestAnchor_DetectsDBHeadChange(t *testing.T) {
	ctx := context.Background()
	s := isolatedStore(t)
	dir := t.TempDir()
	seedAnchorEntity(t, s)
	if _, err := s.AnchorChain(ctx, dir); err != nil {
		t.Fatal(err)
	}
	seedAnchorEntity(t, s) // 库内链前进，但尚未重新锚定
	v, err := s.VerifyAnchor(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if v.OK || !strings.Contains(v.Detail, "differs from db head") {
		t.Fatalf("must detect stale anchor: %+v", v)
	}
}

func TestAnchor_DetectsFileTamper(t *testing.T) {
	ctx := context.Background()
	s := isolatedStore(t)
	dir := t.TempDir()
	seedAnchorEntity(t, s)
	a, err := s.AnchorChain(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%020d.json", a.Seq))
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.ReplaceAll(string(data), a.HeadHash, strings.Repeat("0", 64))
	if bad == string(data) {
		t.Fatal("tamper patch did not apply")
	}
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := s.VerifyAnchor(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if v.OK || !strings.Contains(v.Detail, "hash mismatch") {
		t.Fatalf("must detect tampered anchor file: %+v", v)
	}
}
