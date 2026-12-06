// Package spec 实现 M7 Spec 看板：声明式 YAML → 校验 → 渲染。
// 契约要点：Spec 只能引用已注册指标（口径无第二实现）；组件部分降级而非整页失败；
// 权限切片在语义层完成（渲染结果随调用者 scope 而异）。设计文档见 docs/design/modules/m7-spec-dashboard.md。
package spec

import (
	"context"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

// Spec 是声明式看板定义。
type Spec struct {
	Title      string      `yaml:"title" json:"title"`
	Project    string      `yaml:"project" json:"project"`
	Components []Component `yaml:"components" json:"components"`
}

// Component 是看板组件。
type Component struct {
	Type   string `yaml:"type" json:"type"` // metric_card / signal_list
	Title  string `yaml:"title" json:"title"`
	Metric string `yaml:"metric,omitempty" json:"metric,omitempty"` // 仅 metric_card
	Kind   string `yaml:"kind,omitempty" json:"kind,omitempty"`     // 仅 signal_list（信号 kind 过滤）
}

// Engine 渲染引擎（依赖语义层唯一出口 + 指标注册表）。
type Engine struct {
	store *ledger.Store
	sem   *semantic.Engine
}

// NewEngine 构造。
func NewEngine(store *ledger.Store, sem *semantic.Engine) *Engine {
	return &Engine{store: store, sem: sem}
}

// Validate 校验 Spec：结构 + 指标引用必须在注册表中（口径无第二实现）。
// 返回错误列出全部问题（一次反馈）。
func (e *Engine) Validate(s Spec) error {
	var problems []string
	if strings.TrimSpace(s.Title) == "" {
		problems = append(problems, "title required")
	}
	if strings.TrimSpace(s.Project) == "" {
		problems = append(problems, "project required")
	}
	if len(s.Components) == 0 {
		problems = append(problems, "at least one component")
	}
	for i, c := range s.Components {
		switch c.Type {
		case "metric_card":
			if c.Metric == "" {
				problems = append(problems, fmt.Sprintf("component[%d]: metric required", i))
			} else if !e.metricRegistered(c.Metric) {
				problems = append(problems, fmt.Sprintf("component[%d]: metric %q not registered (available: %s)", i, c.Metric, strings.Join(e.sem.RegisteredMetrics(), ", ")))
			}
		case "signal_list":
			// kind 可空 = 全部信号
		default:
			problems = append(problems, fmt.Sprintf("component[%d]: unknown type %q", i, c.Type))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("spec invalid: %s", strings.Join(problems, "; "))
	}
	return nil
}

func (e *Engine) metricRegistered(name string) bool {
	for _, n := range e.sem.RegisteredMetrics() {
		if n == name {
			return true
		}
	}
	return false
}

// Parse 从 YAML 解析 Spec。
func Parse(data []byte) (Spec, error) {
	var s Spec
	if err := yaml.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("parse spec: %w", err)
	}
	return s, nil
}

// Load 从 Git 管理的 YAML 文件读取 Spec（M7 取舍 1：文件是唯一真相源，平台不另存副本）。
// 只做 I/O + 解析；指标引用校验由 Engine.Validate 负责（依赖注册表，启动期一次性执行）。
func Load(path string) (Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Spec{}, fmt.Errorf("read spec %s: %w", path, err)
	}
	return Parse(data)
}

// Render 渲染 HTML。组件级失败 → 错误卡（部分降级），不阻塞整页。
// 权限切片：所有取数经语义层（caller 决定可见粒度）。
func (e *Engine) Render(ctx context.Context, caller semantic.Caller, s Spec) (string, error) {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>")
	b.WriteString(escape(s.Title))
	b.WriteString("</title><style>body{font-family:-apple-system,sans-serif;margin:24px;background:#f4f5f7}h1{font-size:20px}.grid{display:flex;gap:16px;flex-wrap:wrap}.card{background:#fff;border-radius:8px;padding:16px;min-width:220px;box-shadow:0 1px 3px rgba(0,0,0,.1)}h2{font-size:14px;color:#6b778c;margin:0 0 8px}.num{font-size:32px;font-weight:600;color:#172b4d}.err{color:#bf2600;background:#ffebec;border:1px solid #f8c4c4;border-radius:4px;padding:8px}.sig{font-size:13px;color:#172b4d;padding:4px 0;border-bottom:1px solid #ebecf0}.masked{color:#97a0af}.fresh{font-size:12px;color:#6b778c;margin-top:16px}</style></head><body>")
	b.WriteString("<h1>" + escape(s.Title) + "</h1><div class='grid'>")

	for i, c := range s.Components {
		switch c.Type {
		case "metric_card":
			n, err := e.sem.Aggregate(ctx, caller, c.Metric, s.Project)
			if err != nil {
				b.WriteString(errorCard(i, c, err)) // 部分降级：错误卡
				continue
			}
			b.WriteString(fmt.Sprintf("<div class='card'><h2>%s</h2><div class='num'>%d</div><div class='fresh'>%s</div></div>",
				escape(c.Title), n, escape(c.Metric)))
		case "signal_list":
			sigs, err := e.sem.Query(ctx, caller, ledger.EntityFilter{Project: s.Project, Type: "signal"})
			if err != nil {
				b.WriteString(errorCard(i, c, err))
				continue
			}
			b.WriteString(fmt.Sprintf("<div class='card'><h2>%s</h2>", escape(c.Title)))
			shown := 0
			for _, sig := range sigs {
				kind := ledger.KindOf(sig.Ext)
				if c.Kind != "" && kind != c.Kind {
					continue
				}
				ownerHTML := escape(sig.Owner)
				if sig.Owner == "masked" {
					ownerHTML = "<span class='masked'>masked</span>"
				}
				b.WriteString(fmt.Sprintf("<div class='sig'>[%s] %s · owner %s · %s</div>", escape(kind), escape(sig.Title), ownerHTML, escape(sig.Status)))
				shown++
			}
			if shown == 0 {
				b.WriteString("<div class='sig'>（无信号）</div>")
			}
			b.WriteString("</div>")
		}
	}
	b.WriteString("</div></body></html>")
	return b.String(), nil
}

func errorCard(i int, c Component, err error) string {
	return fmt.Sprintf("<div class='card'><h2>%s</h2><div class='err'>组件错误（其余组件不受影响）：%v</div></div>", escape(c.Title), err)
}

func escape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#39;")
	return r.Replace(s)
}
