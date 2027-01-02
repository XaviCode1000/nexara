-- H1-04 review follow-ups (docs/BACKLOG.md): deferred raw packets and connection rights of other roles.
-- Compatibility: compatible (new column with default, new index, privilege grants only).

-- ========== Deferred packets: backoff counter and selection index (R4-001, R4-002) ==========
alter table security.raw_packet add column if not exists retry_count integer not null default 0;
create index if not exists raw_packet_retry_at_idx on security.raw_packet (retry_at) where decoded_at is null;

-- ========== Other roles keep access to the maintenance databases (R3-002) ==========
-- 0002 revoked CONNECT from PUBLIC on postgres and template1 for the application roles. PUBLIC cannot be
-- closed for the application roles alone, so the non-application roles are named here and template1 is
-- restored to its default.
do $$ declare r text; begin
  for r in select rolname from pg_roles where rolname not in ('app_owner', 'app_api', 'app_ingest', 'app_audit', 'app_tasks') loop
    execute format('grant connect on database postgres to %I', r);
  end loop;
  execute 'grant connect on database template1 to public';
end $$;
