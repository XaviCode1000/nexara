# H1-14 · History and alerts

Branch `feat/h1-14-history-alerts` in its own worktree, base `281ada7` (main after H1-13).

## Specs

- **S1** `docs/BACKLOG.md` H1-14 verbatim:
  **Do:** `GET /assets/{id}/readings`, `GET /alerts` and `POST /alerts/{id}/acknowledge`.
  **Acceptance**
  - 24 h at most per request, with gaps marked.
  - Each query leaves a row in the log, with asset and interval (`asset.history` for readings, `alert.read` for alerts).
  - "I'm on it" uses `write`, saves who and when, and does not close the alert. A `reader` cannot use it.
  ```bash
  cd go && go test -run 'TestHistory|TestAlerts' ./cmd/gps
  ```
- **S2** All three routes are in the H1-12/H1-13 `contracts/go/api` `Server` and respect the existing rules: session cookie `__Host-session` required (401 without valid session); organization always comes from the session (`security.session_org`), never from the client; a client-supplied `org_id` in URL/query/body/header is rejected 400 before any DB work (reuse the H1-13 guard); no suppression comments; standard library only in core `contracts/go/*.go`; API code stays in `contracts/go/api`/`cmd/gps`.
- **S3** One request = one database transaction (DL-37) opened with `security.open_request` (or `security.continue_request` if a cursor is used): readings use action `asset.history` with the asset id and interval (`p_asset`, `p_from`, `p_to`); alerts use `alert.read`; acknowledge uses `write`. Every handler commits only after all reads/writes, and rolls back on errors. A query for an asset or alert outside the caller's organization (or non-existent) returns 404 with the same body for both (do not leak existence). `app_api` cannot read `security.session`, `security.app_user` or `security.membership` directly: acknowledge needs the signed-in user id, so add forward migration `contracts/sql/migrations/0008_session_user.sql` (never edit 0001–0007) with a least-privilege `security.session_user(bytea) returns bigint` (or equivalent) `security definer` function granted to `app_api` only, bump schema version 7 → 8 in `cmd/gps/schema.go`, expect 8 rows in `migrate_test.go`, move later-migration fixtures to `0009_*.sql` in `migrate_test.go`, `schema_test.go`, `migrate_applied_test.go`, and update `contracts/sql/test_permissions.py` for the new function.
- **S4** `GET /assets/{asset_id}/readings`: query parameters `from` and `to` (RFC3339 UTC); missing or invalid → 400. The interval is strictly at most 24 h (`to - from <= 24h`); longer → 400, no log row written. Response marks gaps: read `reading` history for the asset (all visible sensors/channels; `quality` and `value` may be null; `estimated_time`; `observed_at`, `received_at`) and mark gaps using the existing core gap rule (`contracts/go/*` gap code — reuse it rather than inventing another rule). Return UTC RFC3339 times, explicit units; shape keys documented in `docs/ARCHITECTURE.md`. `asset_id` may be the route id or a name? Backlog says `{id}`: accept the numeric asset id (or the same id form used by `live.example.json` assets if H1-13 assets endpoint returns names — inspect `contracts/go/api/assets.go`). Chosen asset and interval must appear in the `asset.history` access-log row (p_asset, p_from, p_to).
- **S5** `GET /alerts`: returns the organization's alerts for the live UI (notices joined with incident state: rule, asset, sensor, start, kind, open/closed, acked_by name or id, acked_at; decide a stable JSON list shape and document it). Do not include other organizations' rows (RLS) and only the session organization. The request writes an `alert.read` access-log row (use `security.open_request` with action `alert.read`, org from session).
- **S6** `POST /alerts/{id}/acknowledge`: "I'm on it". Opens one transaction with `security.open_request(token, org, 'write')`; updates the notice row for that id and session org setting `acked_by` = signed-in user id (from `security.session_user`) and `acked_at = now()` (idempotent rules: keep the first acker if already acked or return current values; document); does NOT close the alert (incident `end_at`/notice closed state untouched); returns the updated notice. A `reader` cannot use it: `write` is only for admin/operator (existing `security.own_org()`), so reject with 403 (and no update); unknown id of another organization and non-existent id both 404 with same body; no session 401. Acceptance: who and when saved.
- **S7** Tests in `contracts/go/cmd/gps`: `TestHistory` and `TestAlerts` against the real `gps` binary and scratch databases (as in `assets_test.go`). Cover at least: no session 401; client `org_id` variants 400 before DB; readings >24 h → 400 without access-log row; valid interval → readings + gaps marked + one `asset.history` access-log row with asset and interval; unknown asset / other-company asset both 404; `GET /alerts` lists only own org and writes one `alert.read` row; acknowledge by operator saves `acked_by` and `acked_at`, leaves incident open, returns who/when; reader acknowledge 403 and nothing changed; other-company/unknown alert id 404 same body and nothing changed. Add 3+ new compiling Go mutants in `contracts/mutants.sh` and update every quoted count (68 → new total) in `contracts/test.sh`, `README.md`, `docs/SECURITY.md`, `docs/TESTING.md`, `docs/ARCHITECTURE.md`, plus permissions count if changed (currently 121 OK).
- **S8** Docs: `docs/BACKLOG.md` "**Implemented** (date)" note under H1-14 in H1-13 style, `docs/ARCHITECTURE.md` (endpoints, shapes, gap rule, session user function), `docs/SECURITY.md` (acknowledge write guard, no client org, session_user least privilege), `docs/TESTING.md`; `mise run lint`, `mise run test-all` (must end with `N of N detected` matching the count), `mise run size`. Never edit `mise.toml`, `mise.lock`, `contracts/go/.golangci.yml`, `contracts/quality/`; no suppression comments; English only. Commit with Conventional Commit on the branch; do not push or open a PR (parent owns delivery and native review).

## Tasks

- **T1** · S1, S2, S3 · inspect H1-13 API, 0004 rules tables, reading history/gap core code, permissions; add migration 0008 `session_user`, schema 8/8, fixtures 0009, `test_permissions.py`
- **T2** · S4, S5, S6 · implement `GET /assets/{id}/readings`, `GET /alerts`, `POST /alerts/{id}/acknowledge` in `contracts/go/api` (one transaction each via `open_request`)
- **T3** · S7 · `TestHistory` and `TestAlerts`, 3+ Go mutants and all count updates
- **T4** · S8 · docs, `mise run lint`, `mise run test-all`, `mise run size`, commit

## Log

- **L1** User: organize remaining Milestone 1 work into separate PRs in dependency order and implement one at a time.
- **L2** BACKLOG H1-14: see S1.
- **L3** Parent delegated to `gentle-ai-worker` (context backstop); parent owns checks, native review, PR, merge.

- **L4** Worker `my8ml3cf-2-ve2z` failed with 429 before touching files; parent implemented T1–T4 inline: `0008_session_user.sql` (session_user, alert_org, notice/incident alert_read policies), `contracts/go/api/history.go`, routes in `api.go`, `TestHistory` and `TestAlerts`, 4 new Go mutants (68→72), permissions 126 OK, schema 8/8 and fixtures 0009, docs. Gap rule: intervals longer than 2×30 s cadence without readings, including interval edges. Alerts return notice/incident fields only (alert.read cannot read asset/rule tables by DL-42).
