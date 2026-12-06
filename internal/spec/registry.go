package spec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

// Registry 是 Spec 注册/默认选择/渲染缓存的唯一入口（M7 取舍 3 的当前态）。
// 部署≠发布：注册一个 Spec 不等于将其设为默认，默认切换是显式动作。
type Registry struct {
	engine      *Engine
	mu          sync.RWMutex
	specs       map[string]Spec
	defaultName string
	cache       map[string]cacheEntry
}

type cacheEntry struct {
	html      string
	expiresAt time.Time
}

func NewRegistry(engine *Engine) *Registry {
	return &Registry{engine: engine, specs: map[string]Spec{}, cache: map[string]cacheEntry{}}
}

// RegisterSpec 校验后注册 Spec（只增语义版本，不修改已注册内容）。
func (r *Registry) RegisterSpec(ctx context.Context, name string, s Spec) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("spec name required")
	}
	if err := r.engine.Validate(s); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.specs[name] = s
	if r.defaultName == "" {
		r.defaultName = name
	}
	return nil
}

// SetDefaultSpec 显式切换默认 Spec（未注册则拒绝）。
func (r *Registry) SetDefaultSpec(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.specs[name]; !ok {
		return fmt.Errorf("spec %q not registered", name)
	}
	r.defaultName = name
	return nil
}

// SpecNames 返回已注册名称（稳定排序）。
func (r *Registry) SpecNames() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.specs))
	for n := range r.specs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (r *Registry) DefaultName() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.defaultName
}

// cacheKey 绑定 spec 内容、调用者属性与 30 秒新鲜度窗口；不同 scope 永不复用同一缓存。
func cacheKey(name string, s Spec, caller semantic.Caller, bucket int64) string {
	payload, _ := json.Marshal(map[string]any{
		"name": name, "spec": s, "user": caller.User, "role": caller.Role,
		"projects": caller.Projects, "groups": caller.Groups, "bucket": bucket,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// RenderDefault 用默认 Spec 渲染；缓存键含 spec hash / viewer scope / freshness 窗口。
func (r *Registry) RenderDefault(ctx context.Context, caller semantic.Caller) (string, error) {
	r.mu.RLock()
	name, spec := r.defaultName, r.specs[r.defaultName]
	r.mu.RUnlock()
	if name == "" {
		return "", fmt.Errorf("no default spec registered")
	}
	key := cacheKey(name, spec, caller, time.Now().Unix()/30)
	r.mu.RLock()
	hit, ok := r.cache[key]
	r.mu.RUnlock()
	if ok && time.Now().Before(hit.expiresAt) {
		return hit.html, nil
	}
	html, err := r.engine.Render(ctx, caller, spec)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	r.cache[key] = cacheEntry{html: html, expiresAt: time.Now().Add(30 * time.Second)}
	r.mu.Unlock()
	return html, nil
}
