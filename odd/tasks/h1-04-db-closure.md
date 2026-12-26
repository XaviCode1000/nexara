# h1-04-db-closure

Feature: H1-04 · Close what was left open in the database (Milestone 1, block A · Base) · Scope: `contracts/sql/migrations/0002_*.sql`, `contracts/go/pg/store.go`, `contracts/sql/test_permissions.py`, `contracts/mutants.sh`, `contracts/test.sh` · Date: 2026-12-26

## Specs

- **S1** — `docs/BACKLOG.md` H1-04 **Do:** "one migration and fixes in `go/pg/store.go` and `sql/schema.sql`, for the known defects ([list](VERIFICATION.md#4-known-defects-not-fixed)) and DL-42."
- **S2** — `docs/BACKLOG.md` H1-04: "`security.open_request` rejects an action that is not in the closed list: `asset.live`, `asset.history`, `alert.read`, `write`, `export`, `admin.permission`, `admin.session`."
- **S3** — `docs/BACKLOG.md` H1-04: "`alert.read` can only read alerts and `write` records \"I'm on it\"; `alert.read` cannot write (DL-42)."
- **S4** — `docs/BACKLOG.md` H1-04: "`app_api`, `app_ingest` and `app_audit` may only connect to the project database."
- **S5** — `docs/BACKLOG.md` H1-04: "Lack of a partition (SQLSTATE 23514) is no longer treated as an \"impossible datum\": the packet stays pending."
- **S6** — `docs/BACKLOG.md` H1-04: "The stored position is identical to the received one: it is rounded, not truncated."
- **S7** — `docs/BACKLOG.md` H1-04: "Absolute session cap: `expires_at <= least(created_at + interval '90 days', last_seen_at + interval '30 days')`; using a session never extends it past 90 days from sign-in (DL-42)."
- **S8** — `docs/BACKLOG.md` H1-04: "Support requires a second factor valid 12 h for every action, including reads; other roles keep it only for `export` and `admin.%` (DL-42)."
- **S9** — `docs/BACKLOG.md` H1-04: "A shared permission shows only `position` and `reading` rows with `observed_at >= asset_permission.valid_from`, even if `received_at >= valid_from`; earlier measurements stay invisible (DL-42)."
- **S10** — `docs/BACKLOG.md` H1-04: "Each point has its test and its breakage in `mutants.sh`."
- **S11** — `docs/BACKLOG.md` H1-04 check: `./test.sh --todo` (run from `contracts/`).
- **S12** — `docs/DECISIONS.md` DL-42 (a): "Absolute session cap of **90 days from sign-in**, even when in use; the **30-day inactivity expiry** is kept, so `expires_at` may never exceed 90 days from `created_at` nor 30 days from `last_seen_at`."
- **S13** — `docs/DECISIONS.md` DL-42 (b): "The **support account requires a second factor always**, including reads, valid **12 h**; other users keep it only for `export` and `admin.*`."
- **S14** — `docs/DECISIONS.md` DL-42 (c): "A shared permission shows only measurements **taken from its `valid_from`**, even if they arrived later."
- **S15** — `docs/DECISIONS.md` DL-42 (d): "`alert.read` is the closed action for reading alerts; `write` is used for \"I'm on it\"".
- **S16** — `docs/VERIFICATION.md` §4 defects assigned to H1-04: "The action of `security.open_request` is free text"; "`app_api` can connect to the `postgres` database"; "Missing partition treated as an \"impossible value\" when decoding"; "The position is truncated instead of rounded".
- **S17** — `AGENTS.md`: "A migration already applied **must not be edited**"; new migrations are numbered and forward only (DL-33).
- **S18** — `AGENTS.md`: "A task is done when: Its check and `mise run test-all` pass." + "The new test **fails** if the change is removed. If it protects something important, add its breakage to `mutants.sh` and raise the count in `test.sh`."

## Tasks

- **T1** (S1-S4, S7-S9, S12-S17) — migration `0002_*.sql` (closed action list, alert.read/write split, connect restriction, session cap, support second factor, permission valid_from visibility) + permission tests · commit pending
- **T2** (S1, S5, S6, S16) — `gps`/`pg` store fixes: 23514 keeps the packet pending; position rounded not truncated, with tests · commit pending
- **T3** (S10, S11, S18) — breakages in `mutants.sh`, count in `test.sh`, docs counts, `mise run test` and `mise run test-all` · commit pending

## Log

- **L1** — User request verbatim:

````text
ok atacamos a H1-04 pero sincroniza tu trabajo con el otro para no pisarte
````

- **L2** — Coordination with peer session `01a2aeff-ede7-728f-b269-ac82f99…` (task `PR A quality debt`, worktree `../nexara-wt/chore/quality-debt`, branch `chore/quality-debt`): its uncommitted diff touches `contracts/go/cmd/gps/migrate.go`, `contracts/go/ingest.go`, `contracts/go/pg/store.go`, `contracts/go/rules.go` (refactor-only, no behavior change, per its `odd/tasks/quality-gate.md` S10); its PR B later adds steps to `contracts/test.sh`, `contracts/quality/`, `mise.toml`, docs. Message sent announcing this worktree `../nexara-wt/feat/h1-04-db-closure`, branch `feat/h1-04-db-closure`, created from `origin/main` at `1369977`; no reply received yet.
- **L3** — Worktree `../nexara-wt/feat/h1-04-db-closure` created from `origin/main` at `1369977`. `gentle-ai-explore` failed at once with `429 rate limit: maximum 4 requests per minute`; the change surface was mapped inline instead (0001 schema, `pg/store.go`, `cmd/gps/schema.go`, `migrate.go`, `sql/test_permissions.py`, `mutants.sh`, `test.sh`, counts in docs).
- **L4** — Decisions at implementation time: closed action list checked after session and membership (a foreign organization still answers `no access`); reads of telemetry allowed only for `asset.live` (live state), `asset.history`, `export` and `admin.%`; `write` sees `asset` and `asset_permission` of its own organization only, because PostgreSQL applies SELECT policies to the rows an UPDATE reads; `alert.read` sees no telemetry and cannot write; session constraint replaced and existing rows clamped before it is added; support requires the 12 h second factor for every action; `shared_assets` returns `(asset_id, valid_from)` and each shared policy compares `observed_at >= valid_from`; CONNECT revoked from PUBLIC on every other database and granted to `app_owner, app_api, app_ingest, app_audit` on the project database; `security.raw_packet.retry_at` with a 30 s pause for missing partitions; `minSchemaVersion` and `knownSchemaVersion` bumped to 2 and the schema tests' fixtures moved to 0003 for "later" migrations; the impossible-data case of `TestAbsurdDateDoesNotBlockQueue` uses a NOT VALID check constraint because `1e39::real` does not fail in PostgreSQL.
- **L5** — Evidence so far: `sql/test_permissions.py` (NO_COST) → `83 OK, 0 failures`; focused `go test ./pg -run 'TestAbsurd|TestPosition|TestTwoGps|TestSuddenDeath'` → `ok`.
- **L6** — Two corrections after the first `mise run test-all`: (1) revoking CONNECT on every other database broke `app_ingest`'s access to the project database whenever a migration ran on a temporary database of the same server, so 0002 revokes PUBLIC only on `postgres`, `template1` and the current database, and grants the project database to `app_owner, app_api, app_ingest, app_audit`; `test_permissions.py` opens `postgres` before the migration so a missing revoke is visible, and checks with a `probe_app` role that only the application roles connect to the project database. (2) The mutants for the missing partition must hit `if missingPartition(err) {` and `if !permanent(err) {`; the earlier targets did not match or were dead code. Now 84 permission checks and 41 breakages, 41 of 41 detected in a scratch server.
- **L7** — `mise run test-all` passed: exit 0, `84 OK, 0 failures`, `41 of 41 detected`, data races ok (job-2, 3m14s). Committed as `47e0a17 feat(db): close open database defects and DL-42 (H1-04)` on `feat/h1-04-db-closure` (339 authored lines, 1 work-unit commit).
- **L8** — Native review due (assess: tier high, 339 lines). Lineage `review-d2910b43c58917b2` frozen on the committed range `1369977..47e0a17`, lenses risk, resilience, reliability. Every reviewer capture (group x2, single risk slot) failed with `429 Too many requests` from `custom.tokenrouter/deepseek/deepseek-v4.1-flash-1214-free`; blocker category `provider-unavailable`, scope `review-step`, `automatic_retry: false`. Delivery (push and PR) waits for the review to be collected and acknowledged; branch stays committed locally.
- **L9** — Native review completed: all three lens slots collected (risk, resilience, reliability), the provider refuter raised one candidate-caused finding `R1-001` (asset/asset_permission view policies depended on `own_org()`), the correction plan declared 13 diff lines and the fix replaced that dependency with `security.write_org()` (action `write` only) plus a strengthened `alert.read` assertion; the targeted validator accepted the correction and the approved authority was acknowledged and burned (`review-d2910b43c58917b2`). Non-blocking advisory findings from the reviewers, kept as later work: R3-001 (missing-partition detection matches the English error text, localized servers may differ), R3-002 (revoking PUBLIC CONNECT on `postgres`/`template1` affects other non-superuser roles of the cluster), R4-001 (no index with `retry_at`; deferred packets are scanned on every poll), R4-002 (fixed 30 s retry with no backoff or terminal state), R4-003 (the retry update after rollback has no `decoded_at is null` guard and can race another decoder).
