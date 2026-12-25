-- Permission contract, access log and data separation. Tested on PostgreSQL 17.12 and 18.7,
-- which are also the minimum versions: earlier ones have RLS security bugs (docs/SECURITY.md).
-- Central idea: a query only sees rows if a request was opened in THIS transaction,
-- and opening it writes the log. Without a row in the log, 0 data rows.

do $$ declare v int := current_setting('server_version_num')::int; begin
  if v < 170012 or (v >= 180000 and v < 180007) then raise exception 'PostgreSQL % has RLS security bugs: use 17.12, 18.7 or later', current_setting('server_version'); end if;
end $$;

-- Roles are shared by all databases on the server: create them only if missing (H1-03).
do $$ begin
  if not exists (select 1 from pg_roles where rolname = 'app_api') then create role app_api login; end if;         -- the API: reads only through RLS and executes functions
  if not exists (select 1 from pg_roles where rolname = 'app_ingest') then create role app_ingest login; end if; -- ingestion: writes telemetry, does not serve users
  if not exists (select 1 from pg_roles where rolname = 'app_audit') then create role app_audit login; end if;   -- log queries
  if not exists (select 1 from pg_roles where rolname = 'app_owner') then create role app_owner nologin; end if; -- owner of the tables; NOT a superuser, so RLS applies to it too
end $$;
do $$ begin execute format('grant create on database %I to app_owner', current_database()); end $$;
grant create on schema public to app_owner;
set role app_owner;
create schema security;           -- security functions and tables, outside the API's reach
-- PostgreSQL lets anyone execute a new function. Not here: each one is granted by hand.
-- It must be global for the role; limiting it to "in schema security" removes nothing.
alter default privileges revoke execute on functions from public;

-- ========== Organizations and hierarchy ==========
create type security.org_kind as enum ('platform', 'distributor', 'subdistributor', 'customer');
create table security.org (
  id bigint generated always as identity primary key,
  parent_id bigint references security.org(id),
  kind security.org_kind not null, name text not null,
  check ((kind = 'platform') = (parent_id is null)));
-- Ancestors already resolved: the policy does not walk the tree on every query.
create table security.org_ancestor (org_id bigint references security.org(id), ancestor_id bigint references security.org(id), primary key (org_id, ancestor_id));
create index on security.org_ancestor (ancestor_id);
create function security.org_validate() returns trigger language plpgsql as $$
declare p security.org_kind;
begin
  if tg_op = 'UPDATE' and (new.parent_id is distinct from old.parent_id or new.kind <> old.kind) then
    raise exception 'moving an organization requires a reviewed migration';
  end if;
  if new.kind <> 'platform' then
    select kind into p from security.org where id = new.parent_id;
    if p is null or p >= new.kind then raise exception 'invalid hierarchy: % under %', new.kind, p; end if;
  end if;
  return new;
end $$;
create trigger org_validate before insert or update on security.org for each row execute function security.org_validate();
create function security.org_expand() returns trigger language plpgsql as $$
begin
  insert into security.org_ancestor select new.id, new.id
    union all select new.id, ancestor_id from security.org_ancestor where org_id = new.parent_id;
  return null;
end $$;
create trigger org_expand after insert on security.org for each row execute function security.org_expand();

-- Feature flags. Missing or false = off. In v1 there is no enabled row.
create table security.feature_flag (name text primary key, enabled boolean not null default false, changed_by text not null, changed_at timestamptz not null default now());
insert into security.feature_flag values ('distributor_hierarchy', false, 'v1');

-- ========== Users and sessions ==========
create table security.app_user (id bigint generated always as identity primary key, name text not null, active boolean not null default true);
create table security.membership (user_id bigint references security.app_user(id), org_id bigint references security.org(id), role text not null check (role in ('admin', 'operator', 'reader', 'support')), primary key (user_id, org_id));
create table security.session (
  token_hash bytea primary key,              -- SHA-256 of the token; the token is not stored
  user_id bigint not null references security.app_user(id), device text not null,
  created_at timestamptz not null default now(), last_seen_at timestamptz not null default now(),
  expires_at timestamptz not null default now() + interval '30 days',   -- 30 days WITHOUT use; using it renews it
  mfa_at timestamptz,                        -- last second factor passed on this device
  revoked_at timestamptz, check (expires_at <= last_seen_at + interval '30 days'));

-- ========== Access log: append only ==========
create table security.access_log (
  id uuid not null default gen_random_uuid(), accessed_at timestamptz not null default clock_timestamp(),
  user_id bigint not null, org_id bigint not null, session_hash bytea not null,
  action text not null, asset_id bigint, valid_from timestamptz, valid_to timestamptz,
  reason text, ip inet, txid xid8 not null default pg_current_xact_id(),
  primary key (accessed_at, id)) partition by range (accessed_at);
create index on security.access_log (id);
create index on security.access_log (org_id, accessed_at);
create function security.append_only() returns trigger language plpgsql as $$ begin raise exception 'the access log cannot be modified'; end $$;
create trigger append_only before update or delete on security.access_log for each row execute function security.append_only();
create trigger append_only_truncate before truncate on security.access_log for each statement execute function security.append_only();

-- Opens the request. It is the only entry point for the API: validates session and membership, and records it.
create function security.open_request(p_token bytea, p_org bigint, p_action text, p_asset bigint default null, p_from timestamptz default null, p_to timestamptz default null, p_reason text default null, p_ip inet default null)
returns uuid language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
declare s security.session; r text; t security.org_kind; i uuid;
begin
  select * into s from security.session where token_hash = sha256(p_token) and revoked_at is null and expires_at > now();
  if not found then raise exception 'invalid session' using errcode = '28000'; end if;
  select p.role, o.kind into r, t from security.membership p join security.org o on o.id = p.org_id join security.app_user u on u.id = p.user_id and u.active
    where p.user_id = s.user_id and p.org_id = p_org;
  if not found then raise exception 'no access to that organization' using errcode = '42501'; end if;
  -- Only administration and export require a second factor, and it is valid for 12 h. Reading never requires it.
  if (p_action = 'export' or p_action like 'admin.%') and coalesce(s.mfa_at, '-infinity') < now() - interval '12 hours' then
    raise exception 'second factor required' using errcode = '42501'; end if;
  if s.last_seen_at < now() - interval '1 day' then update security.session set last_seen_at = now(), expires_at = now() + interval '30 days' where token_hash = s.token_hash; end if;
  if t = 'platform' and coalesce(length(trim(p_reason)), 0) < 10 then raise exception 'support requires a reason' using errcode = '42501'; end if;
  insert into security.access_log (user_id, org_id, session_hash, action, asset_id, valid_from, valid_to, reason, ip)
    values (s.user_id, p_org, s.token_hash, p_action, p_asset, p_from, p_to, p_reason, p_ip) returning id into i;
  perform set_config('app.request', i::text, true);
  return i;
end $$;

-- The live map repeats the same read every few seconds: one log row covers 5 minutes.
create function security.continue_request(p_token bytea, p_id uuid) returns boolean language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
begin
  perform 1 from security.access_log a where a.id = p_id and a.action = 'asset.live' and a.session_hash = sha256(p_token) and a.accessed_at > now() - interval '5 minutes';
  if found then perform set_config('app.request', p_id::text, true); end if;
  return found;
end $$;

-- Organizations visible in this request. Empty if there is no valid request.
-- p_live: current-state tables accept 'asset.live'; history does not. Thus a row in
-- the log that says "live map" cannot hide a history read.
create function security.visible_orgs(p_live boolean) returns bigint[] language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  with p as (
    select a.org_id, o.kind from security.access_log a join security.session s on s.token_hash = a.session_hash and s.revoked_at is null and s.expires_at > now()
      join security.org o on o.id = a.org_id
      -- Removing someone from the organization, or disabling them, also cuts what was already open.
      join security.membership pe on pe.user_id = a.user_id and pe.org_id = a.org_id join security.app_user u on u.id = a.user_id and u.active
    where a.id = nullif(current_setting('app.request', true), '')::uuid and a.accessed_at > now() - interval '5 minutes'
      and case when a.action = 'asset.live' then p_live else a.txid = pg_current_xact_id_if_assigned() end)
  select coalesce(array_agg(distinct v), '{}') from p, lateral (
    select p.org_id where p.kind <> 'platform'
    union all select x.org_id from security.org_ancestor x where x.ancestor_id = p.org_id
      and (p.kind = 'platform' or p.kind in ('distributor', 'subdistributor')
           and exists (select 1 from security.feature_flag where name = 'distributor_hierarchy' and enabled))) q(v)
$$;
-- Writing is never inherited: only over the request's organization, and only if the log says it writes.
create function security.own_org() returns bigint language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select a.org_id from security.access_log a join security.membership p on p.user_id = a.user_id and p.org_id = a.org_id and p.role in ('admin', 'operator')
  where a.id = nullif(current_setting('app.request', true), '')::uuid and a.txid = pg_current_xact_id_if_assigned() and (a.action = 'write' or a.action like 'admin.%') $$;

-- Granting data to another company is administration: admin role and 'admin.*' request, which already required a second factor.
create function security.own_org_admin() returns bigint language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select a.org_id from security.access_log a join security.membership p on p.user_id = a.user_id and p.org_id = a.org_id and p.role = 'admin'
  where a.id = nullif(current_setting('app.request', true), '')::uuid and a.txid = pg_current_xact_id_if_assigned() and a.action like 'admin.%' $$;

-- ========== Assets and cross-company permissions ==========
create table asset (id bigint generated always as identity primary key, org_id bigint not null references security.org(id), name text not null, kind text not null);
create table asset_permission (
  id bigint generated always as identity primary key, org_id bigint not null references security.org(id),  -- who grants (owner)
  grantee_org_id bigint not null references security.org(id), asset_id bigint not null references asset(id),
  data_kind text not null check (data_kind in ('sensor', 'position')), valid_from timestamptz not null, valid_to timestamptz, revoked_at timestamptz);
create index on asset_permission (grantee_org_id, data_kind) where revoked_at is null;

-- ========== Devices, sensors and installations with dates ==========
-- In MAC mode the Teltonika frame does NOT carry the MAC: only the slot (10800 = slot 1). The MAC comes from
-- security.slot, which must reflect the GPS configuration. Each link has a validity range and does not overlap.
create extension btree_gist;
create table security.device (id bigint generated always as identity primary key, imei text not null unique check (imei ~ '^[0-9]{15}$'), model text, firmware text, cadence interval not null default '30 s');
create table security.sensor (id bigint generated always as identity primary key, mac text not null unique check (mac ~ '^[0-9A-F]{12}$'), org_id bigint not null references security.org(id), label text);
create table security.slot (device_id bigint not null references security.device(id), slot smallint not null check (slot between 1 and 4), sensor_id bigint not null references security.sensor(id), validity tstzrange not null,
  verified_at timestamptz,           -- last time the GPS's actual configuration was read
  exclude using gist (device_id with =, slot with =, validity with &&));
create table security.device_installation (device_id bigint not null references security.device(id), asset_id bigint not null references asset(id), validity tstzrange not null, exclude using gist (device_id with =, validity with &&));
create table security.sensor_installation (sensor_id bigint not null references security.sensor(id), asset_id bigint not null references asset(id), validity tstzrange not null, exclude using gist (sensor_id with =, validity with &&));
create table security.unknown_imei (imei text primary key, attempts bigint not null default 1, first_seen timestamptz not null default now(), last_seen timestamptz not null default now(), ip inet);

-- ========== Telemetry: raw, history and current state, separated ==========
create table security.raw_packet (   -- in security: no customer sees it, it mixes data from several companies
  id bigint generated always as identity, received_at timestamptz not null, device_id bigint not null, codec text not null,
  record_count smallint not null, frame bytea not null, decoded_at timestamptz, error text, primary key (received_at, id)) partition by range (received_at);
create index on security.raw_packet (id) where decoded_at is null;
create table security.record (        -- idempotency: one row per AVL record
  device_id bigint not null, observed_at timestamptz not null, hash bytea not null, packet_id bigint not null, received_at timestamptz not null,
  arrival text not null check (arrival in ('live', 'late')), primary key (device_id, observed_at, hash)) partition by range (observed_at);
-- Impossible time: no partitions by date, because the date is precisely what is not reliable.
create table security.quarantine (device_id bigint not null, observed_at timestamptz not null, hash bytea not null, packet_id bigint not null, received_at timestamptz not null, primary key (device_id, observed_at, hash));
-- Valid readings from a slot nobody has registered. After linking it, they are recovered from raw.
create table security.unlinked_slot (device_id bigint not null references security.device(id), slot smallint not null, first_seen timestamptz not null, last_seen timestamptz not null, occurrences bigint not null, primary key (device_id, slot));
create function security.recover_unlinked_slot(p_device bigint, p_slot smallint) returns bigint language sql as $$
  with v as (delete from security.unlinked_slot where device_id = p_device and slot = p_slot returning first_seen, last_seen),
  -- Only if the raw packet is still there: deleting the key of a retired packet would open the door to duplicates.
  r as (delete from security.record r using v where r.device_id = p_device and r.observed_at between v.first_seen and v.last_seen
    and exists (select 1 from security.raw_packet c where c.device_id = p_device and c.id = r.packet_id) returning r.packet_id),
  p as (update security.raw_packet set decoded_at = null where device_id = p_device and id in (select packet_id from r) returning 1)
  select count(*) from p $$;
-- Raw lives 90 days from the end of its month (90 to 121 in total). A month with undecoded packets or
-- with errors is NOT deleted automatically: that is exactly the one that will need reprocessing. Returns one row per expired month.
create function security.retire_raw(p_today date, p_force boolean default false) returns table (partition text, pending bigint, with_error bigint, retired boolean) language plpgsql as $$
begin
  for partition in select c.relname from pg_inherits i join pg_class c on c.oid = i.inhrelid where i.inhparent = 'security.raw_packet'::regclass
      and to_date(right(c.relname, 7), 'YYYY_MM') + interval '1 month 90 days' <= p_today order by 1 loop
    execute format('select count(*) filter (where decoded_at is null), count(*) filter (where error is not null) from security.%I', partition) into pending, with_error;
    retired := p_force or pending + with_error = 0;
    if retired then execute format('drop table security.%I', partition); end if;
    return next;
  end loop;
end $$;
create table position (
  org_id bigint not null, asset_id bigint not null, device_id bigint not null, observed_at timestamptz not null, received_at timestamptz not null,
  lat int not null, lon int not null, speed smallint, primary key (asset_id, observed_at, device_id)) partition by range (observed_at);
create table reading (
  org_id bigint not null, asset_id bigint not null, sensor_id bigint not null, channel text not null, observed_at timestamptz not null, estimated_time boolean not null,
  received_at timestamptz not null, value real, quality text not null, error text, device_id bigint not null,
  primary key (sensor_id, channel, observed_at, device_id)) partition by range (observed_at);
create index on reading (asset_id, observed_at);
create table reading_state (       -- last valid reading AND last attempt, per sensor
  org_id bigint not null, asset_id bigint not null, sensor_id bigint not null, channel text not null,
  value real, observed_at timestamptz, received_at timestamptz, last_attempt_at timestamptz not null, last_quality text not null,
  primary key (sensor_id, channel));
create table position_state (org_id bigint not null, asset_id bigint primary key, observed_at timestamptz not null, received_at timestamptz not null, lat int not null, lon int not null);

-- ========== RLS ==========
do $$ declare t text; begin
  foreach t in array array['asset', 'asset_permission', 'position', 'reading', 'reading_state', 'position_state'] loop
    execute format('alter table %I enable row level security; alter table %I force row level security', t, t);
    execute format('create policy view on %I for select to app_api using (org_id = any ((select security.visible_orgs(%L))::bigint[]))', t, t not in ('position', 'reading'));
  end loop;
end $$;
create policy write on asset for insert to app_api with check (org_id = (select security.own_org()));
create policy update on asset for update to app_api using (org_id = (select security.own_org())) with check (org_id = (select security.own_org()));
create policy "grant" on asset_permission for insert to app_api with check (org_id = (select security.own_org_admin()) and exists (select 1 from asset a where a.id = asset_id and a.org_id = asset_permission.org_id));
-- Revoking is one-way: undoing it would be granting, and granting requires admin role and second factor.
create policy revoke on asset_permission for update to app_api using (org_id = (select security.own_org()) and revoked_at is null) with check (org_id = (select security.own_org()) and revoked_at is not null);

-- Shared data enters through a valid permission, asset by asset and data kind by data kind.
create function security.shared_assets(p_data_kind text, p_live boolean) returns bigint[] language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select coalesce(array_agg(asset_id), '{}') from public.asset_permission
  where grantee_org_id = any (security.visible_orgs(p_live)) and data_kind = p_data_kind and revoked_at is null and valid_from <= now() and (valid_to is null or valid_to > now()) $$;
create policy shared on reading for select to app_api using (asset_id = any ((select security.shared_assets('sensor', false))::bigint[]));
create policy shared on reading_state for select to app_api using (asset_id = any ((select security.shared_assets('sensor', true))::bigint[]));
create policy shared on position for select to app_api using (asset_id = any ((select security.shared_assets('position', false))::bigint[]));
create policy shared on position_state for select to app_api using (asset_id = any ((select security.shared_assets('position', true))::bigint[]));

-- FORCE also stops the owner: without this policy, security.shared_assets() would always return empty.
create policy internal on asset_permission for select to app_owner using (true);
-- Ingestion writes telemetry from all organizations, but does not touch assets or permissions.
do $$ declare t text; begin
  foreach t in array array['position', 'reading', 'reading_state', 'position_state'] loop
    execute format('create policy ingest on %I for all to app_ingest using (true) with check (true)', t);
    execute format('grant select, insert, update on %I to app_ingest', t);
  end loop;
end $$;

-- ========== Partitions ==========
-- Without a partition for today nothing is saved, and without saving there is no ACK: it must be called every day, not only at install.
-- History covers 7 months back because a GPS with no network delivers data up to 180 days old (freshness.go).
create function security.ensure_partitions(p_today date) returns int language plpgsql set timezone = 'UTC' as $$
declare t record; m date; name text; n int := 0;
begin
  perform pg_advisory_xact_lock(hashtext('security.ensure_partitions'));
  for t in select * from (values ('security.raw_packet', 0), ('security.access_log', 0), ('security.record', 7), ('public.position', 7), ('public.reading', 7)) v(table_name, months_back) loop
    for m in select generate_series(date_trunc('month', p_today::timestamp) - make_interval(months => t.months_back), date_trunc('month', p_today::timestamp) + interval '2 months', '1 month') loop
      name := t.table_name || to_char(m, '_YYYY_MM');
      continue when to_regclass(name) is not null;
      execute format('create table %s partition of %s for values from (%L) to (%L)', name, t.table_name, m, (m + interval '1 month')::date);
      -- The parent table's RLS does not protect whoever reads the partition: each one carries its own, no policies = 0 rows.
      if t.table_name like 'public.%' then execute format('alter table %s enable row level security, force row level security', name); end if;
      n := n + 1;
    end loop;
  end loop;
  return n;
end $$;
select security.ensure_partitions((now() at time zone 'UTC')::date);

-- ========== Permissions ==========
revoke all on all functions in schema security from public;
grant usage on schema security to app_api, app_ingest, app_audit;
grant execute on function security.open_request, security.continue_request, security.visible_orgs, security.own_org, security.own_org_admin, security.shared_assets to app_api;
grant select on asset, asset_permission, position, reading, reading_state, position_state to app_api;   -- parent tables; never partitions
grant insert (org_id, name, kind), update (name, kind) on asset to app_api;
grant insert (org_id, grantee_org_id, asset_id, data_kind, valid_from, valid_to), update (revoked_at) on asset_permission to app_api;
grant select on security.access_log to app_audit;
grant select, insert, update on security.raw_packet to app_ingest;
grant select, insert on security.record, security.quarantine to app_ingest;
grant select on security.device, security.sensor, security.slot, security.device_installation, security.sensor_installation to app_ingest;
grant select, insert, update on security.unknown_imei, security.unlinked_slot to app_ingest;
create policy ingest on asset for select to app_ingest using (true);
grant select on asset to app_ingest;
reset role;
