-- H1-08 / DL-38: the daily maintenance role. app_tasks can only create
-- partitions and retire raw data; it reads no telemetry, session or log.
do $$ begin
  if not exists (select 1 from pg_roles where rolname = 'app_tasks') then create role app_tasks login; end if;
end $$;
do $$ begin execute format('grant connect on database %I to app_tasks', current_database()); end $$;
grant usage on schema security to app_tasks;
-- Both functions are owned by app_owner (0001); as security definer app_tasks
-- creates partitions and drops raw months without owning any table.
alter function security.ensure_partitions(date) security definer set search_path = pg_catalog, pg_temp;
alter function security.retire_raw(date, boolean) security definer set search_path = pg_catalog, pg_temp;
grant execute on function security.ensure_partitions(date), security.retire_raw(date, boolean) to app_tasks;
-- Every command checks the schema version at startup, so the application roles
-- read the migration table. gps migrate creates it before this file runs;
-- direct SQL runners (test_permissions.py) do not have it.
do $$ begin
  if to_regclass('schema_migration') is not null then
    grant select on schema_migration to app_api, app_ingest, app_audit, app_tasks;
  end if;
end $$;
