package connector

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 期望值来源：docs/design/cross-domain-full-landing.md §3 #8/#9（SPI 四问、游标、身份裁决、邮件默认拒绝）。

func TestFullSourceAndCursor(t *testing.T) {
	ctx := context.Background()
	tracker := NewFixtureSource(repoFixture(t, "tracker.json"))
	var _ FullSource = tracker
	if err := tracker.Health(ctx); err != nil {
		t.Fatalf("health: %v", err)
	}
	projects, err := tracker.ACL(ctx)
	if err != nil || len(projects) == 0 {
		t.Fatalf("acl = %v err=%v", projects, err)
	}
	sy := newTestSyncer(t, store, time.Hour, tracker)
	if err := sy.LoadIdentities(ctx, "test", repoFixture(t, "identities.json")); err != nil {
		t.Fatalf("identities: %v", err)
	}
	if _, err := sy.SyncWithCursor(ctx, "test", tracker.DisplayName()); err != nil {
		t.Fatalf("sync with cursor: %v", err)
	}
	if cursor, ok, err := store.LoadCursor(ctx, tracker.DisplayName()); err != nil || !ok || cursor == "" {
		t.Fatalf("cursor = %q ok=%v err=%v", cursor, ok, err)
	}
}

func TestResolveIdentityConflict(t *testing.T) {
	ctx := context.Background()
	alias := "resolve-" + time.Now().Format("150405.000000000")
	if err := store.UpsertIdentity(ctx, alias, "u-a", "tracker", 0.9, "confirmed"); err != nil {
		t.Fatalf("seed a: %v", err)
	}
	if err := store.UpsertIdentity(ctx, alias, "u-b", "sheet", 0.4, "conflict"); err != nil {
		t.Fatalf("seed b: %v", err)
	}
	if _, err := store.ResolveOwner(ctx, alias); err == nil {
		t.Fatal("conflict must not auto-resolve")
	}
	sy := newTestSyncer(t, store, time.Hour)
	if err := sy.ResolveIdentity(ctx, "arbiter", alias, "u-a", "human decision"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	owner, err := store.ResolveOwner(ctx, alias)
	if err != nil || owner != "u-a" {
		t.Fatalf("owner = %q err=%v, want u-a", owner, err)
	}
}

func TestMailMetadataFailClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "headers.json")
	body := `[{"from":"pm@corp.example","subject":"sprint risk","date":"2026-12-06","project":"project-alpha"}]`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := NewMailSource(path, nil); err == nil {
		t.Fatal("empty domain allowlist must fail closed")
	}
	if _, err := NewMailSource(path, []string{"gmail.com"}); err == nil {
		t.Fatal("personal domain must fail closed")
	}
	mail, err := NewMailSource(path, []string{"corp.example"})
	if err != nil {
		t.Fatalf("shared domain: %v", err)
	}
	recs, err := mail.FetchAll(context.Background())
	if err != nil || len(recs) != 1 || recs[0].Ext["metadata_only"] != true {
		t.Fatalf("metadata records = %+v err=%v", recs, err)
	}
	if err := mail.Health(context.Background()); err != nil {
		t.Fatalf("health: %v", err)
	}
	personal := filepath.Join(dir, "personal.json")
	_ = os.WriteFile(personal, []byte(`[{"from":"someone@qq.com","subject":"s","date":"d","project":"project-alpha"}]`), 0600)
	bad, _ := NewMailSource(personal, []string{"corp.example"})
	if _, err := bad.FetchAll(context.Background()); err == nil {
		t.Fatal("personal domain record must be rejected")
	}
	t.Setenv("AIPM_MAIL_METADATA", "")
	if MailEnabled() {
		t.Fatal("mail connector must default off")
	}
}
