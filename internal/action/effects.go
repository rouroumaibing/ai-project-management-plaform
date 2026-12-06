package action

import (
	"context"
	"encoding/json"
	"fmt"
)

// Effect 是触达效果意图的当前状态（planned/sent/withdrawn/corrected）。
// 与 Touchpoint 分表：提议与决定分记录，correlation ID 贯穿全程。
type Effect struct {
	ID            int64          `json:"id"`
	TouchpointID  int64          `json:"touchpoint_id"`
	CorrelationID string         `json:"correlation_id"`
	Status        string         `json:"status"`
	Intent        map[string]any `json:"intent"`
}

// EffectsFor 按项目列出效果意图，供 UI 展示可审批/可撤回的 correlation ID。
func (s *Store) EffectsFor(ctx context.Context, project string) ([]Effect, error) {
	rows, err := s.pool.Query(ctx, `
		select f.id, f.touchpoint_id, f.correlation_id, f.status, f.intent
		from action_effects f
		join action_touchpoints t on t.id = f.touchpoint_id
		join action_deviations v on v.id = t.deviation_id
		where ($1 = '' or v.scope_project = $1)
		order by f.id`, project)
	if err != nil {
		return nil, fmt.Errorf("query effects: %w", err)
	}
	defer rows.Close()
	var out []Effect
	for rows.Next() {
		var e Effect
		var intent []byte
		if err := rows.Scan(&e.ID, &e.TouchpointID, &e.CorrelationID, &e.Status, &intent); err != nil {
			return nil, fmt.Errorf("scan effect: %w", err)
		}
		_ = json.Unmarshal(intent, &e.Intent)
		out = append(out, e)
	}
	return out, rows.Err()
}
