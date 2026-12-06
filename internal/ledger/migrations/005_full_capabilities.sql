-- 005: 全量落地能力（design.md B1 #3 / B4 / B5 / B5b；plan.md M1/M2）。
-- 只增不改：不修改 001–004 已建对象。

-- B1 #3 ext schema 注册表：名称/类型/语义/版本/是否必填。
CREATE TABLE IF NOT EXISTS ext_schemas (
  name text PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('string','number','boolean','date','array','object')),
  semantic text NOT NULL DEFAULT '',
  version int NOT NULL DEFAULT 1,
  required boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO ext_schemas (name, kind, semantic, version, required) VALUES
  ('severity', 'string', 'severity S0/S1/S2/S3', 1, false),
  ('mitigation', 'string', 'risk mitigation plan', 1, true),
  ('kind', 'string', 'signal kind', 1, false),
  ('evidence', 'array', 'structured evidence projection', 1, false),
  ('subject_refs', 'array', 'subject entity references', 1, false)
ON CONFLICT (name) DO NOTHING;

-- B4 关系模型：实体间链接 + initiative → requirements。
CREATE TABLE IF NOT EXISTS entity_links (
  id bigserial PRIMARY KEY,
  from_id uuid NOT NULL REFERENCES entities(id),
  to_id uuid NOT NULL REFERENCES entities(id),
  relation text NOT NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (from_id, to_id, relation)
);
CREATE TABLE IF NOT EXISTS initiative_requirements (
  initiative_id uuid NOT NULL REFERENCES entities(id),
  requirement_id uuid NOT NULL REFERENCES entities(id),
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (initiative_id, requirement_id)
);

-- B5 补齐建议：按 owner 聚合、批量、周上限；只存建议，不派任务。
CREATE TABLE IF NOT EXISTS suggestion_batches (
  id bigserial PRIMARY KEY,
  project text NOT NULL,
  owner text NOT NULL,
  week date NOT NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project, owner, week)
);
CREATE TABLE IF NOT EXISTS suggestion_items (
  id bigserial PRIMARY KEY,
  batch_id bigint NOT NULL REFERENCES suggestion_batches(id),
  entity_id uuid NOT NULL REFERENCES entities(id),
  field text NOT NULL,
  reason text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (batch_id, entity_id, field)
);
REVOKE UPDATE, DELETE ON suggestion_items FROM ledger_app;

-- M2 游标断点续传：按来源持久化。
CREATE TABLE IF NOT EXISTS connector_cursors (
  source text PRIMARY KEY,
  cursor text NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
REVOKE UPDATE, DELETE ON connector_cursors FROM ledger_app;

-- 用户组（ABAC 属性）：项目白名单之外由可信网关注入的组属性，只能收窄/补充可见范围。
CREATE TABLE IF NOT EXISTS group_projects (
  grp text NOT NULL,
  project text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (grp, project)
);
