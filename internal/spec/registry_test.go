package spec

import (
	"context"
	"testing"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

// TestRegistry_DefaultSwitchAndCacheScope 验证「注册≠发布」与缓存隔离。
// 缓存命中时不触碰 DB，故可用 nil store 做纯契约断言。
func TestRegistry_DefaultSwitchAndCacheScope(t *testing.T) {
	ctx := context.Background()
	r := NewRegistry(NewEngine(nil, semantic.NewEngine(nil)))
	s := Spec{Title: "T", Project: "p", Components: []Component{{Type: "signal_list"}}}

	if err := r.RegisterSpec(ctx, "a", s); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if err := r.RegisterSpec(ctx, "b", s); err != nil {
		t.Fatalf("register b: %v", err)
	}
	if got := r.DefaultName(); got != "a" {
		t.Fatalf("first registered should be default, got %q", got)
	}
	if err := r.SetDefaultSpec("b"); err != nil {
		t.Fatalf("set default: %v", err)
	}
	if got := r.DefaultName(); got != "b" {
		t.Fatalf("default switch failed, got %q", got)
	}
	if err := r.SetDefaultSpec("missing"); err == nil {
		t.Fatal("unregistered spec must not become default")
	}
	if got := r.SpecNames(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("spec names: %v", got)
	}

	callerA := semantic.Caller{User: "u-a", Role: semantic.RolePM, Projects: []string{"p"}}
	callerB := semantic.Caller{User: "u-b", Role: semantic.RolePM, Projects: []string{"p"}}
	bucket := time.Now().Unix() / 30
	keyA := cacheKey("b", s, callerA, bucket)
	keyB := cacheKey("b", s, callerB, bucket)
	if keyA == keyB {
		t.Fatal("different viewers must not share a cache key")
	}
	r.cache[keyA] = cacheEntry{html: "<viewer-a>", expiresAt: time.Now().Add(time.Minute)}
	r.cache[keyB] = cacheEntry{html: "<viewer-b>", expiresAt: time.Now().Add(time.Minute)}

	gotA, err := r.RenderDefault(ctx, callerA)
	if err != nil || gotA != "<viewer-a>" {
		t.Fatalf("viewer A cache: %q, %v", gotA, err)
	}
	gotB, err := r.RenderDefault(ctx, callerB)
	if err != nil || gotB != "<viewer-b>" {
		t.Fatalf("viewer B cache: %q, %v", gotB, err)
	}
	// 换 spec 内容后缓存键必须变化（部署新版本不会复用到旧 HTML）。
	changed := s
	changed.Title = "T2"
	if cacheKey("b", changed, callerA, bucket) == keyA {
		t.Fatal("spec content change must invalidate cache key")
	}
}

func TestRegistry_RejectsInvalidSpec(t *testing.T) {
	r := NewRegistry(NewEngine(nil, semantic.NewEngine(nil)))
	if err := r.RegisterSpec(context.Background(), "bad", Spec{Title: "T"}); err == nil {
		t.Fatal("invalid spec must be rejected at registration")
	}
	if len(r.SpecNames()) != 0 {
		t.Fatal("rejected spec must not appear in registry")
	}
}
