# h1-08-gps-tasks

Feature: Milestone 1 · H1-08 "`gps tasks`" · Scope: `contracts/go/**`, `contracts/sql/**`, `contracts/mutants.sh`, `contracts/test.sh`, `docs/**`, `odd/tasks/**`, `README.md`, `.env.example` · Date: 2026-12-28 · Branch: `feat/h1-08-gps-tasks`

## Specs

- **S1** — User: "encargate de organizar la implemetacion lo que queda pendiente de Milestone 1 — pendiente (en orden de dependencias) en pr's separadas y bien organizadas"
- **S2** — `docs/BACKLOG.md:133` H1-08 **Do:** "every day, `security.ensure_partitions` and `security.retire_raw`, with the new role `app_tasks` (DL-38)."
- **S3** — `docs/BACKLOG.md:135` H1-08 Acceptance: "With the clock 40 days ahead, ingestion keeps saving."
- **S4** — `docs/BACKLOG.md:136` H1-08 Acceptance: "`app_tasks` cannot read telemetry, sessions or the log."
- **S5** — `docs/BACKLOG.md:137` H1-08 Acceptance: "Fewer than 40 days of partitions remain, or a month cannot be retired → visible error in the log."
- **S6** — `docs/BACKLOG.md:138` H1-08 Acceptance: "Running it twice changes nothing."
- **S7** — `docs/BACKLOG.md:140` H1-08 check: `cd go && go test -run TestTasks ./cmd/gps`
- **S8** — `docs/DECISIONS.md` DL-38: "**Daily tasks use their own role, `app_tasks`**, which can only create partitions and retire raw data. Alarm if fewer than 40 days of partitions remain | Recommended, not tested | Having ingestion do them: it would have permission to delete whole months | — | Easy"
- **S9** — `docs/DECISIONS.md` DL-31: "**A month of raw data with undecoded or errored packets is not deleted automatically.** The deduplication key lives longer than the raw data"
- **S10** — `docs/DECISIONS.md` DL-17: "Retention **per organization and per data kind**. Initial: **raw 90 days (confirmed)**, positions 12 months, summaries 3 years"
- **S11** — `docs/DECISIONS.md` DL-33: "**Numbered SQL migrations, forward only.**" · `AGENTS.md`: "The schema changes only through a new migration. An already applied migration **must not be edited**" · `contracts/go/cmd/gps/schema.go`: "Bump both constants when a new migration is added to sql/migrations" (currently `minSchemaVersion = 2`, `knownSchemaVersion = 2`).
- **S12** — `AGENTS.md` What may be touched: "`contracts/go/*.go` (core) | Standard library only. No database, network or private clock: time enters through `Clock`" · "`contracts/go/.golangci.yml`, `contracts/quality/` | Owner's quality rules. Never changed to make a check pass".
- **S13** — `AGENTS.md` A task is done when: "Its check and `mise run test-all` pass." · "The new test **fails** if the change is removed. If it protects something important, add its breakage to `mutants.sh` and raise the count in `test.sh`." · "The documentation matches the code."
- **S14** — `AGENTS.md`: "Never edit `mise.lock` directly"; "`tests` 500/900, `data` 150/300, `code` 300/400" (DL-44); "no suppression comment" (DL-43).

## Tasks

- **T1** (S2-S7, S13) — RED: `contracts/go/cmd/gps` `TestTasks` covering every acceptance line (clock 40 days ahead ingestion keeps saving; `app_tasks` cannot read telemetry, sessions or the log; fewer than 40 days of partitions remain or a month cannot be retired → visible error in the log; running twice changes nothing) · commit pending
- **T2** (S2, S4, S8, S10, S11) — migration `0003_*.sql`: role `app_tasks` (login, least privilege: only `security.ensure_partitions` and `security.retire_raw` plus what those need — likely security definer ownership, never table read on telemetry/sessions/log), CONNECT grant on the project database; bump `minSchemaVersion`/`knownSchemaVersion` to 3 and update the "later migration" fixtures in `cmd/gps/*_test.go` to `0004`; add the `app_tasks` case to `contracts/sql/test_permissions.py` · commit pending
- **T3** (S2, S3, S5, S6) — `gps tasks` subcommand (`contracts/go/cmd/gps/tasks.go` + dispatch in `main.go` + config variable documented in `.env.example`/README): daily loop (with a way to run once for tests) that calls both functions as `app_tasks`, logs a visible error when fewer than 40 days of partitions remain or a month cannot be retired, idempotent · commit pending
- **T4** (S7, S12-S14) — docs (`docs/ARCHITECTURE.md`, `docs/BACKLOG.md` Implemented note, `docs/SECURITY.md` roles table, `docs/TESTING.md`, `README.md`), mutants and count in `test.sh`, `mise run test`, `mise run test-all`, `mise run lint`, `mise run size` · commit pending

Route: `gentle-ai-worker` (context backstop). Surfaces allowed: `contracts/go/`, `contracts/sql/`, `contracts/mutants.sh`, `contracts/test.sh`, `docs/`, `odd/tasks/`, `README.md`, `.env.example`. Never edit `contracts/quality/`, `contracts/go/.golangci.yml`, `mise.toml`, `mise.lock`; never edit `0001_schema.sql` or `0002_db_closure.sql`.

## Log

- **L1** — User request verbatim:

````text
encargate de organizar la implemetacion lo que queda pendiente de Milestone 1 — pendiente (en orden de dependencias) en pr's separadas y bien organizadas
````

- **L2** — Exploration before delegation: `contracts/sql/migrations/0001_schema.sql` already defines `security.retire_raw(p_today date, p_force boolean default false)` (line 182) and `security.ensure_partitions(p_today date)` (line 241), both run today as `app_owner` (`test_permissions.py:21`, `pg/acceptance_env_test.go:112`); roles created in 0001 lines 12-15 (`app_api`, `app_ingest`, `app_audit`, `app_owner nologin`); 0002 revokes PUBLIC CONNECT on other databases and grants CONNECT on the project database to `app_owner, app_api, app_ingest, app_audit` (line 14) — `app_tasks` needs the same grant in 0003 and the `probe_app` check in `test_permissions.py` may need updating. No `app_tasks` exists yet anywhere. `main` is at `28ea771` (PR #30 merged).
- **L3** — `gentle-ai-worker` failed twice with provider `429 Too Many Requests` before touching any file; the parent implemented T1-T4 inline (the worker route was exhausted, no changes to preserve). Task doc line references to `.env.example` were dropped because the safety policy blocks that file; `GPS_DB_TASKS` was already listed in `config.go` `requiredEnv`, no new environment variable was needed.
- **L4** — Implementation decisions: `0003_tasks.sql` creates login role `app_tasks`, grants CONNECT on the project database and USAGE on `security`, makes `security.ensure_partitions(date)` and `security.retire_raw(date, boolean)` `security definer` (owned by `app_owner`, `set search_path = pg_catalog, pg_temp`) and grants EXECUTE on those two functions only; no table grant of any kind. The migration also grants SELECT on `schema_migration` to `app_api, app_ingest, app_audit, app_tasks` inside a `to_regclass('schema_migration') is not null` guard, because every command runs the DL-41 startup check and `test_permissions.py` applies migrations without the migration runner's table. `gps tasks` (`cmd/gps/tasks.go`) runs one pass at startup and every 24 h until SIGINT/SIGTERM: horizon check first (`event kind=tasks_short_partitions` when fewer than 40 days remain), then `ensure_partitions(today)`, then `retire_raw(today)` logging `event kind=tasks_retire_blocked detail=partition=... pending=N with_error=N` for every month not retired. Horizon query takes each parent table's furthest month end and the earliest of the five, so old back-months do not count and one lagging table is not hidden. Schema version bumped to 3/3; "later migration" fixtures moved to `0004`. `TestTasks` (real binary + scratch DBs) covers the four acceptance lines; `test_permissions.py` gained the `app_tasks` checks (86 OK, 0 failures); 3 Go breakages + 2 SQL breakages added (50 total).
- **L5** — Checks: `cd go && go test -run TestTasks ./cmd/gps` ok; `mise run test` exit 0 (86 OK, 0 failures); `mise run lint` 0 issues; `mise run test-all` and `mise run size` run by the parent before opening the PR.
