package ledger

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ApplyMigration 用账本同一套版本表 + advisory lock(722) 执行一片 SQL，
// 供同库独立前缀的模块（如 action）复用——避免第二套并发语义（docs/review-2026-12-05.md C4）。
// 版本号按模块分段：ledger 1–3，action 10+。SQL 必须幂等（CREATE IF NOT EXISTS / REVOKE 可重复）。
func ApplyMigration(ctx context.Context, pool *pgxpool.Pool, version int, sqlText string) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migrate %d acquire: %w", version, err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "select pg_advisory_lock(722)"); err != nil {
		return fmt.Errorf("migrate %d lock: %w", version, err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), "select pg_advisory_unlock(722)") }()

	if err := conn.Conn().PgConn().Exec(ctx,
		"create table if not exists schema_migrations (version int primary key, applied_at timestamptz not null default now())").Close(); err != nil {
		return fmt.Errorf("migrate %d version table: %w", version, err)
	}
	var applied bool
	if err := conn.QueryRow(ctx,
		"select exists(select 1 from schema_migrations where version = $1)", version).Scan(&applied); err != nil {
		return fmt.Errorf("migrate %d check: %w", version, err)
	}
	if applied {
		return nil // 快路径：零 DDL
	}
	// pgconn 简单协议执行整段 SQL（pgx.Conn.Exec 扩展协议不支持多语句）
	if err := conn.Conn().PgConn().Exec(ctx, sqlText).Close(); err != nil {
		return fmt.Errorf("migrate %03d: %w", version, err)
	}
	if _, err := conn.Exec(ctx,
		"insert into schema_migrations (version) values ($1) on conflict (version) do nothing", version); err != nil {
		return fmt.Errorf("migrate %d record: %w", version, err)
	}
	return nil
}
