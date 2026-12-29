-- H1-14: session user for acknowledgements and alert.read policies (DL-42).
-- Compatibility: compatible (new functions and policies only).

set role app_owner;

create function security.session_user(p_token_hash bytea) returns bigint
language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select s.user_id from security.session s
  join security.app_user u on u.id = s.user_id and u.active
  where s.token_hash = p_token_hash and s.revoked_at is null and s.expires_at > now()
$$;

-- Which organization an alert.read request may read alerts for (DL-42: alerts only,
-- never telemetry, assets or state tables).
create function security.alert_org() returns bigint
language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select a.org_id from security.access_log a
  join security.session s on s.token_hash = a.session_hash and s.revoked_at is null and s.expires_at > now()
  join security.membership m on m.user_id = a.user_id and m.org_id = a.org_id
  join security.app_user u on u.id = a.user_id and u.active
  where a.id = nullif(current_setting('app.request', true), '')::uuid
    and a.txid = pg_current_xact_id_if_assigned() and a.action = 'alert.read'
$$;

create policy alert_read on notice for select to app_api using (org_id = (select security.alert_org()));
create policy alert_read on incident for select to app_api using (org_id = (select security.alert_org()));

revoke all on function security.session_user(bytea), security.alert_org() from public;
grant execute on function security.session_user(bytea), security.alert_org() to app_api;

reset role;
