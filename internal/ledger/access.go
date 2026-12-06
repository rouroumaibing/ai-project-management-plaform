package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// PersonalAccess 是一条「谁在何时访问了谁的个人任务明细」记录（design.md C6 ⑤）。
type PersonalAccess struct {
	Seq       int64     `json:"seq"`
	Actor     string    `json:"actor"`
	ActorRole string    `json:"actor_role"`
	Subject   string    `json:"subject"`
	EntityID  string    `json:"entity_id"`
	Project   string    `json:"project"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// LogPersonalAccess 追加访问记录，并在同一事务内写入审计链（100% 可审计）。
func (s *Store) LogPersonalAccess(ctx context.Context, actor, role, subject, entityID, project, reason string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(721)"); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		insert into personal_access_log (actor, actor_role, subject, entity_id, project, reason)
		values ($1, $2, $3, $4, $5, $6)`, actor, role, subject, entityID, project, reason); err != nil {
		return fmt.Errorf("log personal access: %w", err)
	}
	payload, _ := json.Marshal(map[string]string{
		"actor": actor, "role": role, "subject": subject,
		"entity_id": entityID, "project": project, "reason": reason,
	})
	if err := appendAudit(ctx, tx, actor, "personal_access", entityID, string(payload)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PersonalAccessFor 返回被访问人（subject）可见的全部记录，按时间倒序（C6 ⑤：被访问人可查）。
func (s *Store) PersonalAccessFor(ctx context.Context, subject string) ([]PersonalAccess, error) {
	rows, err := s.pool.Query(ctx, `
		select seq, actor, actor_role, subject, entity_id, project, reason, created_at
		from personal_access_log where subject = $1 order by created_at desc, seq desc`, subject)
	if err != nil {
		return nil, fmt.Errorf("personal access for: %w", err)
	}
	defer rows.Close()
	var out []PersonalAccess
	for rows.Next() {
		var a PersonalAccess
		if err := rows.Scan(&a.Seq, &a.Actor, &a.ActorRole, &a.Subject,
			&a.EntityID, &a.Project, &a.Reason, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan personal access: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
