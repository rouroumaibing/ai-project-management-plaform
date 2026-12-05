-- 002: 探索记录 exploration-m0.md §2 差异表 1/2/4 的处置（追加，不破坏 001 已有对象）。
-- 1) entities 扩列：ext/roles/scope_groups（设计 B1：扩展字段吸收变更）
-- 2) entity_provenance：同实体同字段多来源原值并存（B5b：原值保留，展示值另算）——矛盾信号的数据前提
-- 4) identity_map：别名 → user_ref，冲突保留不裁决（契约 §2 ④）
ALTER TABLE entities
  ADD COLUMN IF NOT EXISTS ext jsonb NOT NULL DEFAULT '{}',
  ADD COLUMN IF NOT EXISTS roles jsonb NOT NULL DEFAULT '[]',
  ADD COLUMN IF NOT EXISTS scope_groups jsonb NOT NULL DEFAULT '[]';

-- signal 是第六实体（design.md「核心五实体 + signal」）；001 的 CHECK 枚举放开
ALTER TABLE entities DROP CONSTRAINT IF EXISTS entities_entity_type_check;
ALTER TABLE entities ADD CONSTRAINT entities_entity_type_check
  CHECK (entity_type IN ('requirement', 'task', 'risk', 'issue', 'initiative', 'signal'));

CREATE INDEX IF NOT EXISTS idx_entities_ext_gin ON entities USING gin (ext);
CREATE INDEX IF NOT EXISTS idx_entities_scope_type ON entities (scope_project, entity_type);

CREATE TABLE IF NOT EXISTS entity_provenance (
  id bigserial PRIMARY KEY,
  entity_id uuid NOT NULL REFERENCES entities(id),
  field text NOT NULL,
  source_system text NOT NULL,
  source_ref text NOT NULL,
  value text NOT NULL,
  as_of timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_provenance_entity_field ON entity_provenance (entity_id, field);
-- 追加写纪律在数据库层强制（与 audit_chain 同一纪律：应用角色不可改/删）
REVOKE UPDATE, DELETE ON entity_provenance FROM ledger_app;

CREATE TABLE IF NOT EXISTS identity_map (
  id bigserial PRIMARY KEY,
  alias text NOT NULL,
  user_ref text NOT NULL,
  source_system text NOT NULL,
  confidence numeric NOT NULL DEFAULT 1.0,
  state text NOT NULL DEFAULT 'confirmed' CHECK (state IN ('confirmed', 'conflict')),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_identity_alias_source ON identity_map (alias, source_system);
