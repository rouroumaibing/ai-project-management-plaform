-- 平台身份认证 + 个人层访问日志（M1 gate #7 / design.md C6 ⑤、C7 纪律 3）
-- token 明文不入库：auth_users 只存 sha256(token)；凭证由 secret 文件注入。
create table if not exists auth_users (
  user_id text primary key,
  role text not null check (role in ('pm','dept_lead','exec')),
  projects jsonb not null default '[]'::jsonb,
  token_hash bytea not null unique,
  active boolean not null default true,
  created_at timestamptz not null default now()
);
revoke all on auth_users from ledger_app;
grant select on auth_users to ledger_app;

-- 个人层访问日志：谁在何时访问了谁的任务明细；被访问人可查（C6 ⑤）。
-- 追加写：触发器禁止改删，且每次访问同步写入 audit_chain。
create table if not exists personal_access_log (
  seq bigserial primary key,
  actor text not null,
  actor_role text not null,
  subject text not null,
  entity_id text not null,
  project text not null,
  reason text not null,
  created_at timestamptz not null default now()
);
create index if not exists personal_access_subject_idx on personal_access_log (subject, created_at desc);
drop trigger if exists personal_access_worm on personal_access_log;
create trigger personal_access_worm
  before update or delete on personal_access_log
  for each row execute function forbid_mutation();
revoke all on personal_access_log from ledger_app;
grant select, insert on personal_access_log to ledger_app;
