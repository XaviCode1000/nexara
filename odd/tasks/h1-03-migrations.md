# h1-03-migrations

Feature: Milestone 1 · H1-03 "Migrations and role passwords" · Scope: docs/BACKLOG.md H1-03, DL-33 · Date: 2026-12-26 · Branch: `h1-03-migrations`

## Specs

- **S1** — H1-03 Do: "`gps migrate` applies `sql/migrations/0001_*.sql`, `0002_*.sql`… 0001 is the current `schema.sql`, which moves to that folder (DL-33). Its path must be updated in `test.sh`, `test_permissions.py` and `mutants.sh`."
- **S2** — H1-03 Acceptance: "Empty database → full schema. Repeating it changes nothing."
- **S3** — H1-03 Acceptance: "It also works if the `app_*` roles already exist: they are shared by all databases on the server."
- **S4** — H1-03 Acceptance: "Two at once: one waits for the other. If a file fails, nothing is left half-applied."
- **S5** — H1-03 Acceptance: "A file already applied and modified afterwards is detected by its hash and stops startup."
- **S6** — H1-03 Acceptance: "No SQL contains passwords. A role without a password cannot log in over the network."
- **S7** — H1-03 Check: "`cd go && go test -run TestMigrate ./cmd/gps`"
- **S8** — DL-33 (docs/DECISIONS.md:269): "**Numbered SQL migrations, forward only.** `schema.sql` is the first one. `gps migrate` applies them, with a lock and version table"

## Tasks

- **T1** (S1-S7) — `contracts/go/cmd/gps/migrate_test.go`: failing `TestMigrate` covering every acceptance line · inline · commit `c90d8b3`
- **T2** (S1, S3, S6) — move `contracts/sql/schema.sql` to `contracts/sql/migrations/0001_schema.sql` with idempotent role creation; update `contracts/sql/test_permissions.py`, `contracts/mutants.sh`, `contracts/test.sh` · inline · commit `c90d8b3`
- **T3** (S1, S2, S4, S5, S6) — `gps migrate` in `contracts/go/cmd/gps/`: migration directory, advisory lock, version table with sha256 hash, one transaction per file, safe errors · inline · commit `c90d8b3`
- **T4** (S1, S6) — docs and mutation coverage: `docs/SECURITY.md`, `docs/VERIFICATION.md`, `docs/TESTING.md`, `docs/ARCHITECTURE.md`, `contracts/mutants.sh`/`contracts/test.sh` counts · inline · commit `10dd8e6`
- **T5** (S7) — verification: `go test -run TestMigrate ./cmd/gps` ok; `mise run test-all` exit 0 (67/67 permissions, 30/30 breakages, races ok); independent `gentle-ai-verify` retry passed S1-S5, S7, S8 and marked S6 partial; verifier observations fixed in `93b960b` · inline · commit `93b960b`

Route: inline (one coupled change: the runner, the moved schema and its consumers depend on each other; no independent unit heavy enough for a writer). Test-first: T1 observes RED before T2/T3.

## Log

- **L1** — "arranqué H1-03" (opens docs/BACKLOG.md:69 H1-03; task read verbatim as Specs S1-S7).
- **L2** — Evidence from explore: `contracts/go/cmd/gps/{main.go,config.go,main_test.go}` dispatch subcommands and require `GPS_DB_MIGRATE` for `migrate`; `contracts/sql/schema.sql` creates roles unconditionally at lines 11-14; `test_permissions.py:17` applies `schema.sql`; `mutants.sh:32-35` patches `schema.sql`; `test.sh` calls `test_permissions.py`; `contracts/sql/migrations/` is empty.
- **L3** — Implementation decisions: `gps migrate` resolves `sql/migrations` from the working directory (contracts/ in this repo), takes a session advisory lock `hashtextextended('nexara.migrate', 0)`, keeps `schema_migration(version, name, sha256, applied_at)`, applies each file in one transaction, refuses a recorded file whose name or sha256 changed, refuses an unrecorded file older than an applied one, and scrubs the DSN/password from connect errors. No new env var: `GPS_DB_MIGRATE` is still the only required one. Slice boundary: commit `c90d8b3` holds T1-T3 (633 authored lines, one coupled work unit); docs slice separate.
- **L4** — RED observed: `go test -run TestMigrate ./cmd/gps` failed with `migrate: not implemented yet`, missing `schema_migration`, missing migrations dir and old `schema.sql` path. Then GREEN: `go test -count=1 -run TestMigrate ./cmd/gps` → `ok contracts/cmd/gps 6.048s`. First `mise run test-all` failed because `go test ./...` runs packages in parallel and `pg`'s `TestDatabaseStopped` stopped the shared server under `cmd/gps`; fixed by `-p 1` in `contracts/test.sh` (matches the suite's serial contract). Second `mise run test-all`: exit 0, `migrations: sql/migrations applied twice` OK, permissions 67/67, data races OK, `30 of 30 detected`.
- **L5** — Final verification on committed HEAD (`c90d8b3` code + tests, `10dd8e6` docs): `mise exec -- bash -c 'cd contracts/go && go test -count=1 -run TestMigrate ./cmd/gps'` → `ok contracts/cmd/gps 6.095s` (exit 0). `mise run test-all` (same code tree) → exit 0 in 2m49s: migrations step OK, permissions 67 OK / 0 failures, core and ingestion OK, data races OK, 30 of 30 detected. Independent `gentle-ai-verify` could not run (provider_unavailable: 503 content safety screening unavailable), reported as unavailable rather than retried; S6 coverage is the SQL scan plus `pg_authid.rolpassword is null` for the `app_*` roles (PostgreSQL's own scram/md5 auth rejects passwordless network login). Working tree left untouched: user's uncommitted `AGENTS.md` and `docs/SOURCES.md` are not part of this feature.
- **L6** — Re-run of `gentle-ai-verify` after the human changed model: `TestMigrate` 7/7 PASS (`ok 6.072s`), `./test.sh --todo` exit 0 in 203.7 s (10 steps OK, 67/67 permissions, 30 of 30 detected). Verdicts: S1-S5, S7, S8 pass; S6 partial (SQL scan + `rolpassword is null`; live TCP scram probe rejects passwordless login, but pg_hba is not set by the schema). Observations fixed in `93b960b`: scrub now covers every migrate error; `test_permissions.py` no longer drops cluster-wide roles; `mutants.sh` copies `test.sh`/`mutants.sh` into the mutation layout; new tests for missing applied file, invalid versions (0000, 5 digits), lower unrecorded version and password mentions in comments. Re-run `mise run test-all` after fixes: exit 0 in 2m56s, 67 OK / 0 failures, data races OK, 30 of 30 detected.
