-- M1 账本契约探针（Phase 1 真实探索；每条以独立 psql 调用执行，失败也是有效契约数据）

-- ================= P1: JSONB + GIN 索引 =================
create table if not exists p1_entity (
  id uuid primary key default gen_random_uuid(),
  entity_type text not null,
  title text not null,
  ext jsonb not null default '{}'::jsonb
);
create index if not exists p1_ext_gin on p1_entity using gin (ext);
insert into p1_entity (entity_type, title, ext)
values ('risk', 'probe-risk', '{"severity":"S0","project":"alpha"}'::jsonb);
explain (costs off) select id from p1_entity where ext @> '{"severity":"S0"}'::jsonb;
select count(*) as hits from p1_entity where ext @> '{"severity":"S0"}'::jsonb;

-- ================= P2: 审计表 + 双层 WORM（权限层 + 触发器层） =================
create table if not exists p2_audit (
  seq bigserial primary key,
  actor text not null,
  action text not null,
  payload jsonb not null,
  created_at timestamptz not null default now()
);
insert into p2_audit (actor, action, payload) values ('probe', 'seed', '{}'::jsonb);
create role ledger_app login password 'app_local_dev';
grant select, insert on p2_audit to ledger_app;
revoke create on schema public from ledger_app;

create or replace function forbid_mutation() returns trigger as $$
begin
  raise exception 'audit rows are append-only (WORM): % on % blocked', tg_op, tg_table_name;
end $$ language plpgsql;

create trigger p2_audit_worm
  before update or delete on p2_audit
  for each row execute function forbid_mutation();
