-- H1-04: closes what was left open in the database (docs/VERIFICATION.md section 4, DL-42).
-- Forward only: replaces functions, policies and one check from 0001_schema.sql; nothing is dropped from the data.
-- Compatibility: compatible (older binaries tolerate the new column and functions).

-- ========== The application roles only connect to this database (H1-04) ==========
-- PostgreSQL gives PUBLIC CONNECT on every database, the maintenance ones included. Revoking PUBLIC on another
-- project database would cut its own application off, so only postgres and template1 lose it; this database
-- closes PUBLIC and names who may enter.
do $$ declare d text; begin
  for d in select datname from pg_database where datname in ('postgres', 'template1') loop
    execute format('revoke connect on database %I from public', d);
  end loop;
  execute format('revoke connect on database %I from public', current_database());
  execute format('grant connect on database %I to app_owner, app_api, app_ingest, app_audit', current_database());
end $$;

set role app_owner;

-- ========== Session: absolute cap of 90 days from sign-in (DL-42) ==========
-- Using a session no longer renews it forever: expires_at may never exceed 90 days from created_at.
do $$ declare c text; begin
  for c in select conname from pg_constraint where conrelid = 'security.session'::regclass and contype = 'c'
      and pg_get_constraintdef(oid) like '%expires_at%' loop
    execute format('alter table security.session drop constraint %I', c);
  end loop;
end $$;
update security.session set expires_at = least(created_at + interval '90 days', last_seen_at + interval '30 days')
  where expires_at > least(created_at + interval '90 days', last_seen_at + interval '30 days');
alter table security.session add constraint session_expires_check
  check (expires_at <= created_at + interval '90 days' and expires_at <= last_seen_at + interval '30 days');

-- ========== Requests: closed action list and support second factor (DL-42) ==========
create or replace function security.open_request(p_token bytea, p_org bigint, p_action text, p_asset bigint default null, p_from timestamptz default null, p_to timestamptz default null, p_reason text default null, p_ip inet default null)
returns uuid language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
declare s security.session; r text; t security.org_kind; i uuid;
begin
  select * into s from security.session where token_hash = sha256(p_token) and revoked_at is null and expires_at > now();
  if not found then raise exception 'invalid session' using errcode = '28000'; end if;
  select p.role, o.kind into r, t from security.membership p join security.org o on o.id = p.org_id join security.app_user u on u.id = p.user_id and u.active
    where p.user_id = s.user_id and p.org_id = p_org;
  if not found then raise exception 'no access to that organization' using errcode = '42501'; end if;
  -- The action is a closed list: the log says what the request is for, and nothing else can be written there.
  if p_action is null or p_action not in ('asset.live', 'asset.history', 'alert.read', 'write', 'export', 'admin.permission', 'admin.session') then
    raise exception 'unknown action %', coalesce(p_action, 'null') using errcode = '42501'; end if;
  -- Support requires a second factor for every action, including reads. Others: only export and administration, valid 12 h.
  if (r = 'support' or p_action = 'export' or p_action like 'admin.%') and coalesce(s.mfa_at, '-infinity') < now() - interval '12 hours' then
    raise exception 'second factor required' using errcode = '42501'; end if;
  if s.last_seen_at < now() - interval '1 day' then
    update security.session set last_seen_at = now(), expires_at = least(s.created_at + interval '90 days', now() + interval '30 days') where token_hash = s.token_hash; end if;
  if t = 'platform' and coalesce(length(trim(p_reason)), 0) < 10 then raise exception 'support requires a reason' using errcode = '42501'; end if;
  insert into security.access_log (user_id, org_id, session_hash, action, asset_id, valid_from, valid_to, reason, ip)
    values (s.user_id, p_org, s.token_hash, p_action, p_asset, p_from, p_to, p_reason, p_ip) returning id into i;
  perform set_config('app.request', i::text, true);
  return i;
end $$;

-- Which requests read telemetry: live map and history, export and administration. `write` only writes ("I'm on it")
-- and `alert.read` only reads alerts: neither opens the map, the history or the state tables (DL-42).
create or replace function security.visible_orgs(p_live boolean) returns bigint[] language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  with p as (
    select a.org_id, o.kind from security.access_log a join security.session s on s.token_hash = a.session_hash and s.revoked_at is null and s.expires_at > now()
      join security.org o on o.id = a.org_id
      -- Removing someone from the organization, or disabling them, also cuts what was already open.
      join security.membership pe on pe.user_id = a.user_id and pe.org_id = a.org_id join security.app_user u on u.id = a.user_id and u.active
    where a.id = nullif(current_setting('app.request', true), '')::uuid and a.accessed_at > now() - interval '5 minutes'
      and case when a.action = 'asset.live' then p_live
               when a.action in ('asset.history', 'export', 'admin.permission', 'admin.session') then a.txid = pg_current_xact_id_if_assigned()
               else false end)
  select coalesce(array_agg(distinct v), '{}') from p, lateral (
    select p.org_id where p.kind <> 'platform'
    union all select x.org_id from security.org_ancestor x where x.ancestor_id = p.org_id
      and (p.kind = 'platform' or p.kind in ('distributor', 'subdistributor')
           and exists (select 1 from security.feature_flag where name = 'distributor_hierarchy' and enabled))) q(v)
$$;

-- ========== Shared data starts at valid_from by measurement time (DL-42) ==========
-- write_org() holds only for the action write: PostgreSQL applies SELECT policies to the rows an UPDATE reads, and alert.read sees neither table.
create function security.write_org() returns bigint language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select a.org_id from security.access_log a join security.membership p on p.user_id = a.user_id and p.org_id = a.org_id and p.role in ('admin', 'operator')
  where a.id = nullif(current_setting('app.request', true), '')::uuid and a.txid = pg_current_xact_id_if_assigned() and a.action = 'write' $$;
grant execute on function security.write_org() to app_api;
drop policy view on asset;
drop policy view on asset_permission;
create policy view on asset for select to app_api using (org_id = any ((select security.visible_orgs('true'))::bigint[]) or org_id = (select security.write_org()));
create policy view on asset_permission for select to app_api using (org_id = any ((select security.visible_orgs('false'))::bigint[]) or org_id = (select security.write_org()));
-- Valid_from comes back with the asset so each policy compares it against observed_at, not received_at.
drop policy shared on reading;
drop policy shared on reading_state;
drop policy shared on position;
drop policy shared on position_state;
drop function security.shared_assets(text, boolean);
create function security.shared_assets(p_data_kind text, p_live boolean) returns table (asset_id bigint, valid_from timestamptz)
  language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select ap.asset_id, ap.valid_from from public.asset_permission ap
  where ap.grantee_org_id = any (security.visible_orgs(p_live)) and ap.data_kind = p_data_kind and ap.revoked_at is null and ap.valid_from <= now() and (ap.valid_to is null or ap.valid_to > now()) $$;
grant execute on function security.shared_assets(text, boolean) to app_api;
create policy shared on reading for select to app_api using (exists (select 1 from security.shared_assets('sensor', false) s where s.asset_id = reading.asset_id and reading.observed_at >= s.valid_from));
create policy shared on reading_state for select to app_api using (exists (select 1 from security.shared_assets('sensor', true) s where s.asset_id = reading_state.asset_id and reading_state.observed_at >= s.valid_from));
create policy shared on position for select to app_api using (exists (select 1 from security.shared_assets('position', false) s where s.asset_id = position.asset_id and position.observed_at >= s.valid_from));
create policy shared on position_state for select to app_api using (exists (select 1 from security.shared_assets('position', true) s where s.asset_id = position_state.asset_id and position_state.observed_at >= s.valid_from));

-- ========== Pending packets that failed for want of a partition (H1-04) ==========
-- A packet with no partition for its date is not impossible data: it stays pending and is tried again later.
alter table security.raw_packet add column if not exists retry_at timestamptz;

reset role;
