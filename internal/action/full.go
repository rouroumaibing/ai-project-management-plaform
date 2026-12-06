package action

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// 本文件收敛 M5 全量能力：执行门（默认关闭）、审批/效果意图、预算、静默、
// 计时暂停/升级链、可行动率。原则见 docs/design/cross-domain-full-landing.md：
// 默认拒绝 + 执行门落在真实执行点 + 沉默不等于同意 + 提议与决定分记录。

var (
	ErrRealTouchDisabled = errors.New("real touch disabled: set AIPM_REAL_TOUCH=true explicitly")
	ErrApprovalRequired  = errors.New("approval required for L2/L3 touchpoint")
	ErrBudgetExceeded    = errors.New("daily attention budget exceeded")
	ErrMuted             = errors.New("recipient muted")
)

// Sender 是真实触达通道；平台默认不内嵌任何发送实现，由部署方注入。
type Sender func(ctx context.Context, tp Touchpoint) error

func (e *Engine) audit(ctx context.Context, actor, action, payload string) {
	_ = e.ledger.AppendAuditEvent(ctx, actor, action, "", payload)
}

func dailyBudget() int {
	raw := os.Getenv("AIPM_TOUCH_DAILY_BUDGET")
	if raw == "" {
		return 20
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 20
	}
	return n
}

// PlanReal 生成真实触达计划（shadow=false）+ 效果意图，默认受 AIPM_REAL_TOUCH 执行门控制。
// 计划阶段不发送任何消息；预算与静默在这里生效，S0 可越过预算。
func (e *Engine) PlanReal(ctx context.Context, actor, project, source string) ([]Touchpoint, error) {
	if os.Getenv("AIPM_REAL_TOUCH") != "true" {
		return nil, ErrRealTouchDisabled
	}
	level, contaminated := ClassifyLevel(source)
	rows, err := e.store.pool.Query(ctx, `
		select id, rule_id, entity_id, owner, detail from action_deviations
		where scope_project = $1 and state = 'open'
		  and (paused_until is null or paused_until <= now())
		order by id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Touchpoint
	today := time.Now().UTC().Format("2006-01-02")
	for rows.Next() {
		var devID int64
		var ruleID, entityID, owner string
		var detailJSON []byte
		if err := rows.Scan(&devID, &ruleID, &entityID, &owner, &detailJSON); err != nil {
			return out, err
		}
		var detail map[string]any
		_ = json.Unmarshal(detailJSON, &detail)
		severity := fmt.Sprint(detail["severity"])
		if severity == "S0" {
			// S0 越过预算，但必须单列审计（D2 暴露滥用）。
			e.audit(ctx, actor, "touch_budget_override", fmt.Sprintf(`{"project":%q,"deviation":%d,"reason":"S0"}`, project, devID))
		} else {
			var sent int
			if err := e.store.pool.QueryRow(ctx,
				`select sent from action_budget where scope_project = $1 and day = $2::date`, project, today).Scan(&sent); err == nil && sent >= dailyBudget() {
				return out, ErrBudgetExceeded
			}
		}
		var mutedUntil time.Time
		err := e.store.pool.QueryRow(ctx, `select until from action_mutes where recipient = $1 and until > now()`, owner).Scan(&mutedUntil)
		if err == nil {
			e.audit(ctx, actor, "touch_muted", fmt.Sprintf(`{"recipient":%q,"until":%q}`, owner, mutedUntil.Format(time.RFC3339)))
			continue
		}
		tp := Touchpoint{DeviationID: devID, Recipient: owner, Level: level,
			Contaminated: contaminated, Shadow: false, CreatedAt: time.Now()}
		tp.Projection = []KV{{Key: "rule_id", Value: ruleID}, {Key: "entity_id", Value: entityID}}
		for k, v := range detail {
			tp.Projection = append(tp.Projection, KV{Key: k, Value: fmt.Sprint(v)})
		}
		if err := e.insertTouchpoint(ctx, &tp); err != nil {
			return out, err
		}
		corr := fmt.Sprintf("corr:%d:%d", tp.ID, time.Now().UnixNano())
		intent, _ := json.Marshal(map[string]any{"project": project, "source": source, "level": level})
		if _, err := e.store.pool.Exec(ctx, `
			insert into action_effects (touchpoint_id, correlation_id, intent, status)
			values ($1, $2, $3::jsonb, 'planned')`, tp.ID, corr, string(intent)); err != nil {
			return out, err
		}
		e.audit(ctx, actor, "touch_planned", fmt.Sprintf(`{"touchpoint":%d,"correlation_id":%q}`, tp.ID, corr))
		out = append(out, tp)
	}
	return out, rows.Err()
}

// RecordApproval 记录人工决定（与模型提议分表存；拒绝/超时都不是同意）。
func (e *Engine) RecordApproval(ctx context.Context, approver string, tpID int64, decision, reason, correlationID string) error {
	if decision != "approved" && decision != "rejected" {
		return fmt.Errorf("invalid decision %q", decision)
	}
	_, err := e.store.pool.Exec(ctx, `
		insert into action_approvals (touchpoint_id, approver, decision, reason, correlation_id)
		values ($1, $2, $3, $4, $5)
		on conflict (touchpoint_id, approver) do update set decision = excluded.decision,
		  reason = excluded.reason, created_at = now()`, tpID, approver, decision, reason, correlationID)
	if err != nil {
		return err
	}
	e.audit(ctx, approver, "touch_approved", fmt.Sprintf(`{"touchpoint":%d,"decision":%q,"correlation_id":%q}`, tpID, decision, correlationID))
	return nil
}

// DispatchApproved 只对已批准（L2/L3）或 L1 的计划发送；send 由部署方注入。
func (e *Engine) DispatchApproved(ctx context.Context, actor, correlationID string, send Sender) (int, error) {
	if os.Getenv("AIPM_REAL_TOUCH") != "true" {
		return 0, ErrRealTouchDisabled
	}
	if send == nil {
		return 0, fmt.Errorf("sender required")
	}
	rows, err := e.store.pool.Query(ctx, `
		select f.id, f.touchpoint_id, f.intent, t.level, t.recipient, t.projection
		from action_effects f join action_touchpoints t on t.id = f.touchpoint_id
		where f.status = 'planned' and ($1 = '' or f.correlation_id = $1)
		order by f.id`, correlationID)
	if err != nil {
		return 0, err
	}
	type planned struct {
		effectID, tpID   int64
		intent           []byte
		level, recipient string
		projection       []byte
	}
	var plans []planned
	for rows.Next() {
		var p planned
		if err := rows.Scan(&p.effectID, &p.tpID, &p.intent, &p.level, &p.recipient, &p.projection); err != nil {
			rows.Close()
			return 0, err
		}
		plans = append(plans, p)
	}
	rows.Close()
	// 先全量校验审批，再发送任何一条：避免「前几条已发、后面才因缺审批失败」的半副作用。
	for _, p := range plans {
		if p.level == "L1" {
			continue
		}
		var decision string
		err := e.store.pool.QueryRow(ctx, `
			select decision from action_approvals where touchpoint_id = $1 and decision = 'approved' limit 1`, p.tpID).Scan(&decision)
		if err != nil {
			return 0, ErrApprovalRequired
		}
	}
	sentCount := 0
	for _, p := range plans {
		var t Touchpoint
		t.ID = p.tpID
		t.Level = p.level
		t.Recipient = p.recipient
		t.Contaminated = p.level == "L3"
		_ = json.Unmarshal(p.projection, &t.Projection)
		if err := send(ctx, t); err != nil {
			return sentCount, fmt.Errorf("send touchpoint %d: %w", p.tpID, err)
		}
		if _, err := e.store.pool.Exec(ctx, `update action_effects set status='sent', updated_at=now() where id=$1`, p.effectID); err != nil {
			return sentCount, err
		}
		var intent map[string]any
		_ = json.Unmarshal(p.intent, &intent)
		project, _ := intent["project"].(string)
		if project != "" {
			if _, err := e.store.pool.Exec(ctx, `
				insert into action_budget (scope_project, day, sent) values ($1, current_date, 1)
				on conflict (scope_project, day) do update set sent = action_budget.sent + 1`, project); err != nil {
				return sentCount, err
			}
		}
		e.audit(ctx, actor, "touch_sent", fmt.Sprintf(`{"touchpoint":%d,"recipient":%q}`, p.tpID, p.recipient))
		sentCount++
	}
	return sentCount, nil
}

// WithdrawEffect / CorrectEffect / MuteRecipient 实现红线 #4：未发可撤回、已发可更正、可静默。
func (e *Engine) WithdrawEffect(ctx context.Context, actor string, effectID int64, reason string) error {
	ct, err := e.store.pool.Exec(ctx, `
		update action_effects set status='withdrawn', detail=$2, updated_at=now()
		where id=$1 and status in ('planned','sent')`, effectID, reason)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("effect %d not withdrawable", effectID)
	}
	e.audit(ctx, actor, "touch_withdrawn", fmt.Sprintf(`{"effect":%d,"reason":%q}`, effectID, reason))
	return nil
}

func (e *Engine) CorrectEffect(ctx context.Context, actor string, effectID int64, correction string) error {
	ct, err := e.store.pool.Exec(ctx, `
		update action_effects set status='corrected', detail=$2, updated_at=now()
		where id=$1 and status in ('sent','corrected')`, effectID, correction)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("effect %d not correctable", effectID)
	}
	e.audit(ctx, actor, "touch_corrected", fmt.Sprintf(`{"effect":%d}`, effectID))
	return nil
}

func (e *Engine) MuteRecipient(ctx context.Context, actor, recipient string, until time.Time, reason string) error {
	if recipient == "" || !until.After(time.Now()) {
		return fmt.Errorf("recipient and future until required")
	}
	_, err := e.store.pool.Exec(ctx, `
		insert into action_mutes (recipient, until, reason, created_by) values ($1,$2,$3,$4)
		on conflict (recipient) do update set until=excluded.until, reason=excluded.reason, created_by=excluded.created_by`,
		recipient, until, reason, actor)
	if err != nil {
		return err
	}
	e.audit(ctx, actor, "recipient_muted", fmt.Sprintf(`{"recipient":%q,"until":%q}`, recipient, until.Format(time.RFC3339)))
	return nil
}

// Snooze / FreezeStale 让计时暂停显式化（C3：stale 冻结期间仅人工解除）。
func (e *Engine) Snooze(ctx context.Context, actor string, devID int64, until time.Time) error {
	if err := e.Transition(ctx, actor, devID, "snoozed"); err != nil {
		return err
	}
	if _, err := e.store.pool.Exec(ctx, `update action_deviations set paused_until=$2 where id=$1`, devID, until); err != nil {
		return err
	}
	e.audit(ctx, actor, "deviation_snoozed", fmt.Sprintf(`{"deviation":%d,"until":%q}`, devID, until.Format(time.RFC3339)))
	return nil
}

func (e *Engine) FreezeStale(ctx context.Context, actor string, devID int64) error {
	if err := e.Transition(ctx, actor, devID, "stale"); err != nil {
		return err
	}
	if _, err := e.store.pool.Exec(ctx, `update action_deviations set paused_until=now() + interval '7 days' where id=$1`, devID); err != nil {
		return err
	}
	e.audit(ctx, actor, "deviation_stale_frozen", fmt.Sprintf(`{"deviation":%d}`, devID))
	return nil
}

// EscalateOverdue 对超时未处置偏差按升级链上浮（水平触发：每次调用都重新评估，不靠一次性通知）。
func (e *Engine) EscalateOverdue(ctx context.Context, actor, project string, sla time.Duration) (int, error) {
	rows, err := e.store.pool.Query(ctx, `
		select id from action_deviations
		where scope_project=$1 and state in ('open','acknowledged','snoozed')
		  and escalated_at is null and updated_at < now() - $2::interval`, project, sla.String())
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if _, err := e.store.pool.Exec(ctx, `update action_deviations set escalated_at=now() where id=$1`, id); err != nil {
			return 0, err
		}
		e.audit(ctx, actor, "deviation_escalated", fmt.Sprintf(`{"deviation":%d,"sla":%q}`, id, sla.String()))
	}
	return len(ids), nil
}

// RecordDisposition 记录 PM 对影子触达的处置分类（D1 分母规则：收到不算处置）。
func (e *Engine) RecordDisposition(ctx context.Context, tpID int64, category, reason string) error {
	valid := map[string]bool{"investigate": true, "mitigate": true, "escalate": true, "decide": true, "no_action": true, "unhandled": true}
	if !valid[category] {
		return fmt.Errorf("invalid disposition category %q", category)
	}
	_, err := e.store.pool.Exec(ctx, `
		insert into action_dispositions (touchpoint_id, category, reason)
		values ($1, $2, $3)
		on conflict (touchpoint_id) do update set category=excluded.category, reason=excluded.reason`, tpID, category, reason)
	return err
}

// ActionableRate 是可行动率报告（D2）；分母含未处置触达，避免「收到即处置」虚高。
type ActionableRate struct {
	Project    string  `json:"project"`
	Total      int     `json:"total"`
	Actionable int     `json:"actionable"`
	Unhandled  int     `json:"unhandled"`
	Rate       float64 `json:"rate"`
}

func (e *Engine) ActionableRateReport(ctx context.Context, project string) (ActionableRate, error) {
	var r ActionableRate
	r.Project = project
	err := e.store.pool.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where d.category in ('investigate','mitigate','escalate','decide')),
		       count(*) filter (where d.category is null or d.category = 'unhandled')
		from action_touchpoints t
		join action_deviations v on v.id = t.deviation_id
		left join action_dispositions d on d.touchpoint_id = t.id
		where v.scope_project = $1`, project).Scan(&r.Total, &r.Actionable, &r.Unhandled)
	if err != nil {
		return r, err
	}
	if r.Total > 0 {
		r.Rate = float64(r.Actionable) / float64(r.Total)
	}
	return r, nil
}
