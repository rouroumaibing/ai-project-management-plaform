-- 011: M5 全量能力：审批、效果意图、真实发送执行门、预算、静默、处置分类。
ALTER TABLE action_deviations
  ADD COLUMN IF NOT EXISTS paused_until timestamptz,
  ADD COLUMN IF NOT EXISTS escalated_at timestamptz;

CREATE TABLE IF NOT EXISTS action_approvals (
  id bigserial PRIMARY KEY,
  touchpoint_id bigint NOT NULL REFERENCES action_touchpoints(id),
  approver text NOT NULL,
  decision text NOT NULL CHECK (decision IN ('approved','rejected')),
  reason text NOT NULL DEFAULT '',
  correlation_id text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (touchpoint_id, approver)
);
CREATE TABLE IF NOT EXISTS action_effects (
  id bigserial PRIMARY KEY,
  touchpoint_id bigint NOT NULL REFERENCES action_touchpoints(id),
  correlation_id text NOT NULL,
  intent jsonb NOT NULL,
  status text NOT NULL CHECK (status IN ('planned','sent','withdrawn','corrected','muted')),
  detail text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS action_mutes (
  recipient text PRIMARY KEY,
  until timestamptz NOT NULL,
  reason text NOT NULL DEFAULT '',
  created_by text NOT NULL
);
CREATE TABLE IF NOT EXISTS action_budget (
  scope_project text NOT NULL,
  day date NOT NULL,
  sent int NOT NULL DEFAULT 0,
  PRIMARY KEY (scope_project, day)
);
CREATE TABLE IF NOT EXISTS action_dispositions (
  touchpoint_id bigint PRIMARY KEY REFERENCES action_touchpoints(id),
  category text NOT NULL CHECK (category IN ('investigate','mitigate','escalate','decide','no_action','unhandled')),
  reason text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
REVOKE UPDATE, DELETE ON action_approvals FROM ledger_app;
REVOKE UPDATE, DELETE ON action_effects FROM ledger_app;
