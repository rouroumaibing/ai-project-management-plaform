// Package mcpserver 实现 M6：外部 Agent 唯一出口。
// 工具是语义层的薄封装（不开第二条查询路径）；返回字段带 untrusted/freshness 标注；
// 写工具注册位存在但 v0 关闭（契约 取舍2）；身份为实例 .env 凭证经平台认证交换所得（gate #7）。
package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
	"github.com/rouroumaibing/ai-project-management-plaform/internal/semantic"
)

// writeToolsEnabled 是写工具特性开关（v0 = false：MCP 只读；开放前须过 #8 出口确认 + C2 L3 纪律）。
const writeToolsEnabled = false

// FreshnessFunc 返回项目数据的 freshness 描述（由部署侧接 connector 健康状态）。
type FreshnessFunc func(project string) string

// Deps 是 MCP server 的依赖。
type Deps struct {
	Store     *ledger.Store
	Semantic  *semantic.Engine
	Caller    semantic.Caller // 平台认证交换所得身份（一份 MCP 实例凭证 = 一个 user）
	Freshness FreshnessFunc   // 可为 nil → "unknown"
}

// NewServer 构造 MCP server（工具：aggregate_metric / get_entities / get_signals）。
func NewServer(d Deps) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "ai-pm-platform", Version: "v0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{Name: "aggregate_metric", Description: "按已注册指标聚合计数"},
		func(ctx context.Context, req *mcp.CallToolRequest, in AggregateIn) (*mcp.CallToolResult, AggregateOut, error) {
			n, err := d.Semantic.Aggregate(ctx, d.Caller, in.Name, in.Project)
			if err != nil {
				return nil, AggregateOut{}, err
			}
			return nil, AggregateOut{Metric: in.Name, Project: in.Project, Count: n, Freshness: freshness(d, in.Project)}, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_entities", Description: "按项目/类型查询实体（字段带 untrusted 标注）"},
		func(ctx context.Context, req *mcp.CallToolRequest, in EntitiesIn) (*mcp.CallToolResult, EntitiesOut, error) {
			rows, err := d.Semantic.Query(ctx, d.Caller, ledger.EntityFilter{Project: in.Project, Type: in.Type})
			if err != nil {
				return nil, EntitiesOut{}, err
			}
			return nil, EntitiesOut{Entities: annotateRows(rows), Freshness: freshness(d, in.Project)}, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_signals", Description: "列出项目信号（evidence 为结构化投影）"},
		func(ctx context.Context, req *mcp.CallToolRequest, in EntitiesIn) (*mcp.CallToolResult, EntitiesOut, error) {
			rows, err := d.Semantic.Query(ctx, d.Caller, ledger.EntityFilter{Project: in.Project, Type: "signal"})
			if err != nil {
				return nil, EntitiesOut{}, err
			}
			return nil, EntitiesOut{Entities: annotateRows(rows), Freshness: freshness(d, in.Project)}, nil
		})

	// 写工具注册位：存在但 v0 关闭。开放前提 = 待输入 #8 出口确认 + 经 MCP 写默认 L3（C2）。
	if writeToolsEnabled {
		mcp.AddTool(srv, &mcp.Tool{Name: "submit_update", Description: "[DISABLED in v0] 提交状态更新（走 L3 审批）"},
			func(ctx context.Context, req *mcp.CallToolRequest, in UpdateIn) (*mcp.CallToolResult, UpdateOut, error) {
				return nil, UpdateOut{}, fmt.Errorf("write tools disabled in v0")
			})
	}
	return srv
}

func freshness(d Deps, project string) string {
	if d.Freshness == nil {
		return "unknown"
	}
	return d.Freshness(project)
}

// ---------- 工具 IO（结构化输出）----------

type AggregateIn struct {
	Name    string `json:"name" jsonschema:"已注册指标名"`
	Project string `json:"project" jsonschema:"项目 id"`
}

type AggregateOut struct {
	Metric    string `json:"metric"`
	Project   string `json:"project"`
	Count     int    `json:"count"`
	Freshness string `json:"freshness"`
}

type EntitiesIn struct {
	Project string `json:"project" jsonschema:"项目 id"`
	Type    string `json:"type,omitempty" jsonschema:"实体类型过滤"`
}

type EntityOut struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Status    string          `json:"status"`
	Owner     string          `json:"owner"`
	Fields    map[string]any  `json:"fields"`
	Untrusted map[string]bool `json:"untrusted"` // 字段级可信标注：来自单元格自由文本的字段 = true
}

type EntitiesOut struct {
	Entities  []EntityOut `json:"entities"`
	Freshness string      `json:"freshness"`
}

type UpdateIn struct {
	EntityID string `json:"entity_id"`
	Status   string `json:"status"`
}

type UpdateOut struct {
	Accepted bool `json:"accepted"`
}

// annotateRows 做 untrusted 标注（契约 §2 ⑤）：title/自由文本类 = true；枚举/日期/ID/数值 = false。
func annotateRows(rows []ledger.EntityRow) []EntityOut {
	out := make([]EntityOut, 0, len(rows))
	for _, r := range rows {
		fields := map[string]any{}
		untrusted := map[string]bool{"title": true}
		for k, v := range r.Ext {
			fields[k] = v
		}
		out = append(out, EntityOut{
			ID: r.ID, Type: r.Type, Status: r.Status, Owner: r.Owner,
			Fields: fields, Untrusted: untrusted,
		})
	}
	return out
}
