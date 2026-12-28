-- H1-12: email and credential hash for application users, plus least-privilege
-- functions for sign-in and sign-out. Sessions stay in security.session.
-- Compatibility: compatible (new columns and functions only).

alter table security.app_user add column email text, add column pass_hash text;
alter table security.app_user add constraint app_user_email_key unique (email);

-- Reads one account for a sign-in attempt. The API verifies the Argon2id hash itself.
create function security.login_account(p_email text) returns table (user_id bigint, name text, active boolean, pass_hash text)
language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select u.id, u.name, u.active, coalesce(u.pass_hash, '') from security.app_user u where u.email = lower(trim(p_email))
$$;

-- Opens a session for an active user with at least one membership. expires_at
-- starts at 30 days and never passes 90 days from created_at (session_expires_check).
create function security.open_session(p_user bigint, p_token_hash bytea, p_device text) returns void
language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
begin
  if not exists (select 1 from security.app_user u where u.id = p_user and u.active)
     or not exists (select 1 from security.membership m where m.user_id = p_user) then
    raise exception 'account cannot sign in' using errcode = '42501';
  end if;
  insert into security.session(token_hash, user_id, device) values (p_token_hash, p_user, left(p_device, 200));
end $$;

-- Organizations of the user holding a live session.
create function security.session_orgs(p_token_hash bytea) returns table (org_id bigint, org_name text, role text)
language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select o.id, o.name, m.role from security.session s
  join security.app_user u on u.id = s.user_id and u.active
  join security.membership m on m.user_id = s.user_id
  join security.org o on o.id = m.org_id
  where s.token_hash = p_token_hash and s.revoked_at is null and s.expires_at > now()
  order by o.id
$$;

-- Revokes the session of a presented token at once. Tells whether one was closed.
create function security.close_session(p_token_hash bytea) returns boolean
language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
declare n int;
begin
  update security.session set revoked_at = now() where token_hash = p_token_hash and revoked_at is null;
  get diagnostics n = row_count;
  return n > 0;
end $$;

revoke all on function security.login_account(text), security.open_session(bigint, bytea, text),
  security.session_orgs(bytea), security.close_session(bytea) from public;
grant execute on function security.login_account(text), security.open_session(bigint, bytea, text),
  security.session_orgs(bytea), security.close_session(bytea) to app_api;
