// Package ledger 实现 M1 账本：信封校验写入、追加写审计链（WORM + 哈希链）、
// as-of 字段时点查询、多来源 provenance、身份映射。
// 设计契约见 docs/design/modules/m1-ledger.md，探索证据见 probes/exploration.md、probes/exploration-m0.md。
package ledger

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/001_ledger.sql
var migrationSQL string

//go:embed migrations/002_extend.sql
var extendSQL string

//go:embed migrations/003_drop_dup_indexes.sql
var dropDupIndexesSQL string

//go:embed migrations/004_identity.sql
var identitySQL string

//go:embed migrations/005_full_capabilities.sql
var fullCapabilitiesSQL string

//go:embed migrations/006_auth_groups.sql
var authGroupsSQL string

//go:embed migrations/007_identity_resolution.sql
var identityResolutionSQL string

//go:embed migrations/008_auth_sessions.sql
var authSessionsSQL string

// Entity 是信封必填字段的输入视图（design.md B2）。
type Entity struct {
	Type         string // requirement / task / risk / issue / initiative / signal
	Title        string
	Status       string
	Trust        string // confirmed / suggested
	Owner        string
	ScopeProject string
	SourceSystem string
	SourceRef    string
	Ext          map[string]any // 扩展字段（severity/due_date/kind/subject_refs/evidence…），B1 吸收变更
}

var validTypes = map[string]bool{
	"requirement": true, "task": true, "risk": true, "issue": true, "initiative": true, "signal": true,
}

// validate 在应用层强制信封必填（B1：校验由服务层承担，不依赖前端）。
// 返回错误列出全部缺失/非法字段，一次反馈而不是逐个试错。
func (e Entity) validate() error {
	var missing []string
	if !validTypes[e.Type] {
		missing = append(missing, "entity_type")
	}
	for field, val := range map[string]string{
		"title": e.Title, "status": e.Status, "trust": e.Trust, "owner": e.Owner,
		"scope_project": e.ScopeProject, "source_system": e.SourceSystem, "source_ref": e.SourceRef,
	} {
		if strings.TrimSpace(val) == "" {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("envelope validation failed, missing/invalid: %s", strings.Join(missing, ", "))
	}
	return nil
}

// Store 封装账本连接池。审计链插入用事务级 advisory lock 串行化 prev_hash 读取，防并发断链。
type Store struct {
	pool *pgxpool.Pool
}

// Open 建立连接池。
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close 释放连接池（资源闭环：申请于 Open，释放于 Close）。
func (s *Store) Close() { s.pool.Close() }

// Migrate 依次执行 001/002 迁移。版本表跟踪（schema_migrations）+ 会话级 advisory lock 串行化：
// 多服务进程/多测试包并发启动时，已应用的迁移走快路径零 DDL（并发 DDL 与业务事务成环，smoke 实测 deadlock）。
func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "select pg_advisory_lock(722)"); err != nil {
		return fmt.Errorf("migrate lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), "select pg_advisory_unlock(722)") }()

	// 跟踪表 + 既有库引导（本次改造前已应用 001/002 的库，按对象存在性补记版本）
	bootstrap := `
		create table if not exists schema_migrations (version int primary key, applied_at timestamptz not null default now());
		insert into schema_migrations (version)
		select v from (values (1), (2)) as v(v)
		where to_regclass('audit_chain') is not null and to_regclass('entity_provenance') is not null
		on conflict (version) do nothing`
	mr := conn.Conn().PgConn().Exec(ctx, bootstrap)
	if err := mr.Close(); err != nil {
		return fmt.Errorf("migrate bootstrap: %w", err)
	}

	for i, sqlText := range []string{migrationSQL, extendSQL, dropDupIndexesSQL, identitySQL, fullCapabilitiesSQL, authGroupsSQL, identityResolutionSQL, authSessionsSQL} {
		version := i + 1
		var applied bool
		if err := conn.QueryRow(ctx,
			"select exists(select 1 from schema_migrations where version = $1)", version).Scan(&applied); err != nil {
			return fmt.Errorf("check version %d: %w", version, err)
		}
		if applied {
			continue // 快路径：零 DDL，不与业务事务竞争表锁
		}
		// pgconn 简单协议执行整段 SQL（多语句单事务；pgx.Conn.Exec 扩展协议不支持多语句）
		mr := conn.Conn().PgConn().Exec(ctx, sqlText)
		if err := mr.Close(); err != nil {
			return fmt.Errorf("migrate %03d: %w", version, err)
		}
		if _, err := conn.Exec(ctx,
			"insert into schema_migrations (version) values ($1) on conflict (version) do nothing", version); err != nil {
			return fmt.Errorf("record version %d: %w", version, err)
		}
	}
	return nil
}

// CreateEntity 校验信封后写入实体，并在同一事务内追加审计链与字段历史首行。
// 返回实体 id。信封非法时不落任何数据（E3）。
func (s *Store) CreateEntity(ctx context.Context, actor string, e Entity) (string, error) {
	if err := e.validate(); err != nil {
		return "", err
	}
	ext := []byte("{}")
	if e.Ext != nil {
		if b, err := json.Marshal(e.Ext); err == nil {
			ext = b
		} else {
			return "", fmt.Errorf("marshal ext: %w", err)
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(721)"); err != nil {
		return "", fmt.Errorf("advisory lock: %w", err)
	}
	// 审计哈希链：row_hash = sha256(prev_hash ‖ actor ‖ action ‖ payload)，prev 取链尾（探针 P3c 表达式）
	const createSQL = `
		with prev as (
			select coalesce((select row_hash from audit_chain order by seq desc limit 1), '\x00'::bytea) as p
		), ins as (
			insert into entities (entity_type, title, status, trust, owner, scope_project, source_system, source_ref, ext)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $10::jsonb)
			returning id
		), aud as (
			insert into audit_chain (actor, action, entity_id, payload, prev_hash, row_hash)
			select $9, 'create_entity', ins.id,
			       jsonb_build_object('title', $2, 'status', $3),
			       prev.p,
			       digest(prev.p::text || $9 || 'create_entity' || jsonb_build_object('title', $2, 'status', $3)::text, 'sha256')
			from ins cross join prev
			returning seq
		)
		insert into field_history (entity_id, field, value)
		select id, 'status', $3 from ins
		returning entity_id`
	var id string
	if err := tx.QueryRow(ctx, createSQL,
		e.Type, e.Title, e.Status, e.Trust, e.Owner, e.ScopeProject, e.SourceSystem, e.SourceRef, actor, string(ext),
	).Scan(&id); err != nil {
		return "", fmt.Errorf("create entity: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}
	return id, nil
}

// ErrNotFound 表示目标实体不存在。
var ErrNotFound = fmt.Errorf("entity not found")

// UpdateEntityStatus 更新实体状态：实体行可变；原值经 field_history 关闭区间永久保留（B5b：原值不覆盖）。
func (s *Store) UpdateEntityStatus(ctx context.Context, actor, id, newStatus string) error {
	if strings.TrimSpace(newStatus) == "" {
		return fmt.Errorf("envelope validation failed, missing/invalid: status")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(721)"); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}
	ct, err := tx.Exec(ctx,
		"update entities set status = $2, updated_at = now() where id = $1", id, newStatus)
	if err != nil {
		return fmt.Errorf("update entity: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	// 关闭旧区间（若历史行缺失则忽略——create 路径必然已写入首行）
	if _, err := tx.Exec(ctx,
		"update field_history set valid_to = now() where entity_id = $1 and field = 'status' and valid_to = 'infinity'",
		id); err != nil {
		return fmt.Errorf("close history interval: %w", err)
	}
	if _, err := tx.Exec(ctx,
		"insert into field_history (entity_id, field, value) values ($1, 'status', $2)", id, newStatus); err != nil {
		return fmt.Errorf("append history: %w", err)
	}
	if err := appendAudit(ctx, tx, actor, "update_status", id,
		fmt.Sprintf(`{"status": %q}`, newStatus)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// QueryAt 返回实体各字段在 asOf 时点的值（探针 P4 验证的区间查询模式）。
func (s *Store) QueryAt(ctx context.Context, id string, asOf time.Time) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `
		select distinct on (field) field, value
		from field_history
		where entity_id = $1 and valid_from <= $2 and valid_to > $2
		order by field, valid_from desc`, id, asOf)
	if err != nil {
		return nil, fmt.Errorf("query at: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var field, value string
		if err := rows.Scan(&field, &value); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out[field] = value
	}
	return out, rows.Err()
}

// ChainRow 是哈希链校验的一行结果（探针 P3c/P3d 的 verify_audit_chain）。
type ChainRow struct {
	Seq    int64
	PrevOK bool
	HashOK bool
}

// VerifyAuditChain 重算整条审计链；篡改（含超级用户禁触发器后改写）会表现为 hash_ok=false。
func (s *Store) VerifyAuditChain(ctx context.Context) ([]ChainRow, error) {
	rows, err := s.pool.Query(ctx, "select seq, prev_ok, hash_ok from verify_audit_chain() order by seq")
	if err != nil {
		return nil, fmt.Errorf("verify chain: %w", err)
	}
	defer rows.Close()
	var out []ChainRow
	for rows.Next() {
		var r ChainRow
		if err := rows.Scan(&r.Seq, &r.PrevOK, &r.HashOK); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// appendAudit 在事务内追加一条哈希链审计行（action/payload 由调用方给出）。
func appendAudit(ctx context.Context, tx pgx.Tx, actor, action, entityID, payload string) error {
	var eid *string
	if entityID != "" {
		eid = &entityID
	}
	_, err := tx.Exec(ctx, `
		with prev as (
			select coalesce((select row_hash from audit_chain order by seq desc limit 1), '\x00'::bytea) as p
		)
		insert into audit_chain (actor, action, entity_id, payload, prev_hash, row_hash)
		select $1, $2, $3::uuid, $4::jsonb, prev.p,
		       digest(prev.p::text || $1 || $2 || $4::jsonb::text, 'sha256')
		from prev`, actor, action, eid, payload)
	if err != nil {
		return fmt.Errorf("append audit: %w", err)
	}
	return nil
}

// ---------- 期1 扩展 API（exploration-m0.md 差异表处置）----------

// Provenance 是某实体某字段的一个来源原值（B5b）。
type Provenance struct {
	Field        string
	SourceSystem string
	SourceRef    string
	Value        string
	AsOf         time.Time
}

// AppendProvenance 记录某实体某字段的来源原值（追加写；REVOKE 保证应用角色不可改删）。
func (s *Store) AppendProvenance(ctx context.Context, actor, entityID, field, sourceSystem, sourceRef, value string, asOf time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		insert into entity_provenance (entity_id, field, source_system, source_ref, value, as_of)
		values ($1, $2, $3, $4, $5, $6)`,
		entityID, field, sourceSystem, sourceRef, value, asOf); err != nil {
		return fmt.Errorf("insert provenance: %w", err)
	}
	payload, _ := json.Marshal(map[string]string{"field": field, "source": sourceSystem, "value": value})
	if err := appendAudit(ctx, tx, actor, "append_provenance", entityID, string(payload)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ProvenanceFor 返回该实体某字段的全部来源原值（按来源系统排序，稳定输出）。
func (s *Store) ProvenanceFor(ctx context.Context, entityID, field string) ([]Provenance, error) {
	rows, err := s.pool.Query(ctx, `
		select field, source_system, source_ref, value, as_of
		from entity_provenance
		where entity_id = $1 and field = $2
		order by source_system`, entityID, field)
	if err != nil {
		return nil, fmt.Errorf("provenance for: %w", err)
	}
	defer rows.Close()
	var out []Provenance
	for rows.Next() {
		var p Provenance
		if err := rows.Scan(&p.Field, &p.SourceSystem, &p.SourceRef, &p.Value, &p.AsOf); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// EntityFilter 是 QueryEntities 的过滤条件（空串 = 不过滤）。
type EntityFilter struct {
	ID      string
	Project string
	Type    string
	Owner   string
}

// EntityRow 是查询输出行（ext 透传给语义层/信号引擎；json tag 定 API 契约，小写 snake_case）。
type EntityRow struct {
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	Title        string         `json:"title"`
	Status       string         `json:"status"`
	Trust        string         `json:"trust"`
	Owner        string         `json:"owner"`
	ScopeProject string         `json:"scope_project"`
	SourceSystem string         `json:"source_system"`
	SourceRef    string         `json:"source_ref"`
	Ext          map[string]any `json:"ext"`
	Freshness    string         `json:"freshness,omitempty"` // fresh / stale（来源新鲜度随结果返回）
}

// QueryEntities 按过滤条件列出实体（语义层在其上编译裁剪谓词）。
func (s *Store) QueryEntities(ctx context.Context, f EntityFilter) ([]EntityRow, error) {
	rows, err := s.pool.Query(ctx, `
		select id, entity_type, title, status, trust, owner, scope_project, source_system, source_ref, ext,
		       case when ext->>'freshness' = 'stale' then 'stale' else 'fresh' end
		from entities
		where ($1 = '' or scope_project = $1)
		  and ($2 = '' or entity_type = $2)
		  and ($3 = '' or owner = $3)
		  and ($4 = '' or id::text = $4)
		order by created_at`, f.Project, f.Type, f.Owner, f.ID)
	if err != nil {
		return nil, fmt.Errorf("query entities: %w", err)
	}
	defer rows.Close()
	var out []EntityRow
	for rows.Next() {
		var r EntityRow
		var ext []byte
		if err := rows.Scan(&r.ID, &r.Type, &r.Title, &r.Status, &r.Trust, &r.Owner,
			&r.ScopeProject, &r.SourceSystem, &r.SourceRef, &ext, &r.Freshness); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		if err := json.Unmarshal(ext, &r.Ext); err != nil {
			return nil, fmt.Errorf("unmarshal ext: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- 身份映射（M2 契约 §2 ④：冲突保留，不裁决）----------

var (
	// ErrIdentityConflict 别名映射到多个 user_ref——保留待人工裁决，绝不静默选一个。
	ErrIdentityConflict = errors.New("identity conflict: alias maps to multiple user_refs")
	// ErrIdentityMissing 别名无任何映射。
	ErrIdentityMissing = errors.New("identity missing: no mapping for alias")
)

// UpsertIdentity 写入/更新别名映射（同 alias+source 唯一）。
func (s *Store) UpsertIdentity(ctx context.Context, alias, userRef, source string, confidence float64, state string) error {
	_, err := s.pool.Exec(ctx, `
		insert into identity_map (alias, user_ref, source_system, confidence, state)
		values ($1, $2, $3, $4, $5)
		on conflict (alias, source_system)
		do update set user_ref = excluded.user_ref, confidence = excluded.confidence, state = excluded.state`,
		alias, userRef, source, confidence, state)
	if err != nil {
		return fmt.Errorf("upsert identity: %w", err)
	}
	return nil
}

// IdentitiesFor 返回别名的全部映射行（含冲突，供裁决界面展示）。
func (s *Store) IdentitiesFor(ctx context.Context, alias string) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `
		select user_ref, source_system, confidence, state from identity_map where alias = $1 order by source_system`, alias)
	if err != nil {
		return nil, fmt.Errorf("identities for: %w", err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var userRef, source, state string
		var conf float64
		if err := rows.Scan(&userRef, &source, &conf, &state); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, map[string]any{"user_ref": userRef, "source_system": source, "confidence": conf, "state": state})
	}
	return out, rows.Err()
}

// ResolveOwner 把别名归一为唯一 user_ref；存在冲突行时返回 ErrIdentityConflict（不裁决）。
func (s *Store) ResolveOwner(ctx context.Context, alias string) (string, error) {
	var resolved string
	if err := s.pool.QueryRow(ctx,
		`select coalesce(max(resolved_user_ref), '') from identity_map where alias = $1`, alias).Scan(&resolved); err != nil {
		return "", fmt.Errorf("resolve owner: %w", err)
	}
	if resolved != "" {
		return resolved, nil // 人工裁决指针优先；不改写来源原值
	}
	rows, err := s.pool.Query(ctx, "select user_ref, state from identity_map where alias = $1", alias)
	if err != nil {
		return "", fmt.Errorf("resolve owner: %w", err)
	}
	defer rows.Close()
	var confirmed string
	count := 0
	for rows.Next() {
		var userRef, state string
		if err := rows.Scan(&userRef, &state); err != nil {
			return "", fmt.Errorf("scan: %w", err)
		}
		count++
		if state == "conflict" {
			return "", fmt.Errorf("%w: alias %q", ErrIdentityConflict, alias)
		}
		if confirmed == "" {
			confirmed = userRef
		} else if confirmed != userRef {
			return "", fmt.Errorf("%w: alias %q -> %s vs %s", ErrIdentityConflict, alias, confirmed, userRef)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if count == 0 {
		return "", fmt.Errorf("%w: %q", ErrIdentityMissing, alias)
	}
	return confirmed, nil
}
