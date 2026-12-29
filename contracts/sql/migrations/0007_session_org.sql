-- H1-13: each session remembers the organization chosen at sign-in, and the
-- API can read that organization without table grants.
-- Compatibility: compatible (new nullable column and new function; open_session
-- keeps working with three arguments for single-organization accounts).

set role app_owner;

alter table security.session add column org_id bigint references security.org(id);

drop function security.open_session(bigint, bytea, text);

-- Opens a session for an active user in the chosen organization. Without a
-- chosen organization only a single-organization account is accepted.
create function security.open_session(p_user bigint, p_token_hash bytea, p_device text, p_org bigint default null) returns void
language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
declare chosen bigint;
begin
  if not exists (select 1 from security.app_user u where u.id = p_user and u.active) then
    raise exception 'account cannot sign in' using errcode = '42501';
  end if;
  if p_org is null then
    select m.org_id into chosen from security.membership m where m.user_id = p_user order by m.org_id limit 1;
    if chosen is null then
      raise exception 'account cannot sign in' using errcode = '42501';
    end if;
    if exists (select 1 from security.membership m where m.user_id = p_user and m.org_id <> chosen) then
      raise exception 'choose an organization' using errcode = '42501';
    end if;
  else
    if not exists (select 1 from security.membership m where m.user_id = p_user and m.org_id = p_org) then
      raise exception 'no access to that organization' using errcode = '42501';
    end if;
    chosen := p_org;
  end if;
  insert into security.session(token_hash, user_id, device, org_id)
    values (p_token_hash, p_user, left(p_device, 200), chosen);
end $$;

-- Organization chosen for a live session; zero rows when the session is not valid.
create function security.session_org(p_token_hash bytea) returns bigint
language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select s.org_id from security.session s
  join security.app_user u on u.id = s.user_id and u.active
  join security.membership m on m.user_id = s.user_id and m.org_id = s.org_id
  where s.token_hash = p_token_hash and s.revoked_at is null and s.expires_at > now()
$$;

-- A live map also lists assets shared through a sensor or position permission.
create policy shared on asset for select to app_api using (
  exists (select 1 from security.shared_assets('sensor', true) s where s.asset_id = asset.id)
  or exists (select 1 from security.shared_assets('position', true) s where s.asset_id = asset.id)
);

revoke all on function security.open_session(bigint, bytea, text, bigint), security.session_org(bytea) from public;
grant execute on function security.open_session(bigint, bytea, text, bigint), security.session_org(bytea) to app_api;

reset role;
