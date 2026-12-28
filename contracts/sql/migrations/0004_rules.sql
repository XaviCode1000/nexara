-- H1-10: rules, their state, incidents and notices. Customer data in public,
-- isolated by organization with forced RLS.
-- Compatibility: compatible (new tables only).

set role app_owner;

create table rule (
  id bigint generated always as identity primary key,
  org_id bigint not null references security.org(id),
  name text not null,
  channel text not null,
  min double precision,
  max double precision,
  hysteresis double precision not null default 0.5,
  enter_for interval not null default '10 min',
  exit_for interval not null default '10 min',
  max_gap interval not null default '10 min',
  lost_after interval not null default '10 min',
  remind interval not null default '0',
  enabled boolean not null default true,
  unique (org_id, name),
  check (min is not null or max is not null));

create table rule_state (
  org_id bigint not null references security.org(id),
  rule_id bigint not null references rule(id),
  sensor_id bigint not null references security.sensor(id),
  cond text not null check (cond in ('normal', 'pending', 'active', 'recovering')),
  since timestamptz,
  last_at timestamptz,
  last_seen timestamptz,
  last_bad text,
  no_data boolean not null default false,
  episode_start timestamptz,
  episode_end timestamptz,
  extreme double precision,
  origin text check (origin in ('live', 'detected_later')),
  acked_by bigint references security.app_user(id),
  silenced_until timestamptz,
  last_notice timestamptz,
  held boolean not null default false,
  primary key (rule_id, sensor_id));

create table incident (
  id bigint generated always as identity primary key,
  org_id bigint not null references security.org(id),
  rule_id bigint not null references rule(id),
  asset_id bigint not null references asset(id),
  sensor_id bigint references security.sensor(id),
  start timestamptz not null,
  end_at timestamptz,
  extreme double precision,
  origin text not null check (origin in ('live', 'detected_later')),
  created_at timestamptz not null default now());

create table notice (
  id bigint generated always as identity primary key,
  org_id bigint not null references security.org(id),
  rule_id bigint not null references rule(id),
  asset_id bigint not null references asset(id),
  sensor_id bigint references security.sensor(id),
  incident_id bigint references incident(id),
  start timestamptz not null,
  kind text not null check (kind in ('opened', 'closed', 'reminder', 'data_lost', 'data_back', 'detected_later')),
  acked_by bigint references security.app_user(id),
  acked_at timestamptz,
  created_at timestamptz not null default now(),
  unique nulls not distinct (rule_id, asset_id, sensor_id, start, kind));

-- ========== RLS ==========
do $$ declare t text; begin
  foreach t in array array['rule', 'rule_state', 'incident', 'notice'] loop
    execute format('alter table %I enable row level security; alter table %I force row level security', t, t);
    execute format('create policy view on %I for select to app_api using (org_id = any ((select security.visible_orgs(true))::bigint[]))', t);
    execute format('create policy ingest on %I for all to app_ingest using (true) with check (true)', t);
  end loop;
end $$;
-- PostgreSQL applies SELECT policies to the rows an UPDATE reads: acknowledging
-- a notice requires the write action, not a telemetry read.
create policy ack_read on notice for select to app_api using (org_id = (select security.own_org()));
create policy ack on notice for update to app_api using (org_id = (select security.own_org())) with check (org_id = (select security.own_org()));
create policy write on rule for insert to app_api with check (org_id = (select security.own_org_admin()));
create policy update on rule for update to app_api using (org_id = (select security.own_org_admin())) with check (org_id = (select security.own_org_admin()));

-- ========== Permissions ==========
grant select on rule, rule_state, incident, notice to app_api;
grant insert (org_id, name, channel, min, max, hysteresis, enter_for, exit_for, max_gap, lost_after, remind),
  update (name, channel, min, max, hysteresis, enter_for, exit_for, max_gap, lost_after, remind, enabled) on rule to app_api;
grant update (acked_by, acked_at) on notice to app_api;
grant select on rule to app_ingest;
grant select, insert, update on rule_state, incident, notice to app_ingest;

reset role;
