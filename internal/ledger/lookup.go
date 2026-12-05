// 期2 扩展：来源定位与独立审计事件（拒绝记录等无实体的动作也必须可审计）。
package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FindBySource 按来源打点定位实体（(source_system, source_ref) 是 connector 的幂等键）。
// 返回 (id, true, nil) 命中；(…, false, nil) 不存在。
func (s *Store) FindBySource(ctx context.Context, sourceSystem, sourceRef string) (string, bool, error) {
	var id string
	err := s.pool.QueryRow(ctx,
		"select id from entities where source_system = $1 and source_ref = $2 limit 1",
		sourceSystem, sourceRef).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("find by source: %w", err)
	}
	return id, true, nil
}

// Pool 暴露底层连接池（测试与跨包审计查询用；业务代码应走 Store 方法）。
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// AppendAuditEvent 追加一条独立审计事件（entityID 为空串时落 NULL——拒绝/越权等无实体动作）。
func (s *Store) AppendAuditEvent(ctx context.Context, actor, action, entityID, payload string) error {
	var eid *string
	if entityID != "" {
		eid = &entityID
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(721)"); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		with prev as (
			select coalesce((select row_hash from audit_chain order by seq desc limit 1), '\x00'::bytea) as p
		)
		insert into audit_chain (actor, action, entity_id, payload, prev_hash, row_hash)
		select $1, $2, $3::uuid, $4::jsonb, prev.p,
		       digest(prev.p::text || $1 || $2 || $4::jsonb::text, 'sha256')
		from prev`, actor, action, eid, payload); err != nil {
		return fmt.Errorf("append audit event: %w", err)
	}
	return tx.Commit(ctx)
}
