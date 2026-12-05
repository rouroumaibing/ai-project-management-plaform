-- M5 动作层自有表（exploration-m0.md D 类假设 D2：偏差/触达不入账本实体，同库独立前缀）。
CREATE TABLE IF NOT EXISTS action_deviations (
  id bigserial PRIMARY KEY,
  rule_id text NOT NULL,
  entity_id uuid NOT NULL,
  scope_project text NOT NULL,
  owner text NOT NULL,
  state text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'acknowledged', 'snoozed', 'resolved', 'stale')),
  detail jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (rule_id, entity_id)
);
CREATE INDEX IF NOT EXISTS idx_deviation_project_state ON action_deviations (scope_project, state);

-- 触达记录追加写（影子记录是审计面，不可改删）
CREATE TABLE IF NOT EXISTS action_touchpoints (
  id bigserial PRIMARY KEY,
  deviation_id bigint REFERENCES action_deviations(id),
  recipient text NOT NULL,
  level text NOT NULL CHECK (level IN ('L1', 'L2', 'L3')),
  contaminated boolean NOT NULL DEFAULT false,
  shadow boolean NOT NULL DEFAULT true,
  projection jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_touchpoint_deviation ON action_touchpoints (deviation_id);
REVOKE UPDATE, DELETE ON action_touchpoints FROM ledger_app;
