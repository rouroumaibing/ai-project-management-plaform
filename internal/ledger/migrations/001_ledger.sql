-- M1 账本 schema（首闭环；设计依据 docs/design/modules/m1-ledger.md + probes/exploration.md）
-- 经 pgconn 简单协议整段执行（多语句单事务，任一失败整体回滚 = 迁移原子性）

create extension if not exists pgcrypto;

-- ============ 实体表（信封字段为关系列，扩展走 JSONB） ============
create table if not exists entities (
  id uuid primary key default gen_random_uuid(),
  entity_type text not null check (entity_type in ('requirement','task','risk','issue','initiative')),
  title text not null,
  status text not null,
  trust text not null check (trust in ('confirmed','suggested')),
  owner text not null,
  roles jsonb not null default '[]'::jsonb,
  scope_project text not null,
  source_system text not null,
  source_ref text not null,
  origin jsonb not null default '[]'::jsonb,
  field_provenance jsonb not null default '{}'::jsonb,
  ext jsonb not null default '{}'::jsonb,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index if not exists entities_ext_gin on entities using gin (ext);
create index if not exists entities_scope_idx on entities (scope_project, entity_type);

-- ============ 审计链（追加写；哈希链见 verify_audit_chain） ============
create table if not exists audit_chain (
  seq bigserial primary key,
  actor text not null,
  action text not null,
  entity_id uuid,
  payload jsonb not null,
  prev_hash bytea not null,
  row_hash bytea not null,
  created_at timestamptz not null default now()
);

create or replace function forbid_mutation() returns trigger as $fn$
begin
  raise exception 'audit rows are append-only (WORM): % on % blocked', tg_op, tg_table_name;
end
$fn$ language plpgsql;

drop trigger if exists audit_chain_worm on audit_chain;
create trigger audit_chain_worm
  before update or delete on audit_chain
  for each row execute function forbid_mutation();

-- 哈希链校验（探针 P3c/P3d 验证过的表达式；sha256(prev ‖ actor ‖ action ‖ payload)）
create or replace function verify_audit_chain()
returns table (seq bigint, prev_ok boolean, hash_ok boolean) as $fn$
  with recompute as (
    select seq, actor, action, payload, prev_hash,
      coalesce(lag(row_hash) over (order by seq), '\x00'::bytea) as expected_prev,
      row_hash
    from audit_chain)
  select seq, expected_prev = prev_hash,
         row_hash = digest(expected_prev::text || actor || action || payload::text, 'sha256')
  from recompute
  order by seq
$fn$ language sql stable;

-- ============ 字段历史（as-of 时点查询；探针 P4 验证的模式） ============
create table if not exists field_history (
  entity_id uuid not null,
  field text not null,
  value text not null,
  valid_from timestamptz not null default now(),
  valid_to timestamptz not null default 'infinity'::timestamptz
);
create index if not exists field_history_asof_idx on field_history (entity_id, field, valid_from);

-- ============ 应用角色（幂等；权限层 WORM 见 exploration.md P2a-c） ============
do $do$
begin
  if not exists (select from pg_roles where rolname = 'ledger_app') then
    create role ledger_app login password 'app_local_dev';
  end if;
end
$do$;
revoke create on schema public from ledger_app;
grant usage on schema public to ledger_app;
grant select, insert, update on entities to ledger_app;
grant select, insert on field_history to ledger_app;
grant select, insert on audit_chain to ledger_app;
grant usage on all sequences in schema public to ledger_app;
grant execute on function verify_audit_chain() to ledger_app;

-- ============ 探索期遗留清理（p1/p2/p3/p4 探针表） ============
drop table if exists p1_entity;
drop table if exists p2_audit;
drop table if exists p3_chain;
drop table if exists p4_hist;
