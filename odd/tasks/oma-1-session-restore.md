# oma-1-session-restore

Feature: OMA-1 Keep the signed-in interface after a page reload · Scope: `contracts/go/api/**`, `contracts/go/cmd/gps/**` (tests only), `contracts/web/**`, `contracts/mutants.sh`, `contracts/test.sh`, `docs/**`, `odd/tasks/oma-1-session-restore.md` · Worktree: `/home/xavi/.capy/worktrees/jam_01MB9ZT53259KH7FN97N7T8WFN/nexara-wt/fix/session-restore-on-reload`, branch `fix/session-restore-on-reload`, base `2fe811a` · Date: 2027-01-02

## Specs

- **S1** — `OMA-1` verbatim:
  **Problem.** Reloading the page (or opening the app again in the same browser) drops the user back to the sign-in form even though the server session is still valid. Evidence: `POST /api/v1/session` sets `__Host-session`; replaying it returns `200` on `GET /api/v1/assets`. `contracts/web/src/App.tsx` starts `signedIn` as `false` and only `signIn()` flips it; nothing on mount asks the server.
  **What done looks like.** On mount the app probes the existing session (an existing endpoint or a small `GET /api/v1/session`) and goes straight to the asset list when the cookie is valid, keeping the organization chosen at sign-in. A `401` (expired or revoked session) still shows the sign-in form, and `DELETE /api/v1/session` still signs out immediately. A unit test in `contracts/web` covers "valid session on load → signed in without the form" and "401 on load → sign-in form".
  **Out of scope.** The server side already behaves correctly (DB-backed session, 30-day lifetime per DL-34/DL-42); this is the UI's startup state.
- **S2** — Hard limits that touch this change: the organization comes from the session and is never read from the request (hard limit 3); every customer read goes through `security.open_request` (hard limit 4) — the probe reads no customer data and only asks `security.session_org` whether the session is alive; "I don't know" never becomes "fine": a probe that cannot reach the API shows the sign-in form, never a signed-in shell; time in UTC, explicit units. No migration and no new dependency (`contracts/sql`, `mise.toml`, `package.json` untouched).
- **S3** — Static quality: no suppression comments, 500-line limit per file, standard library only in `contracts/go/api`. The new route is registered in the single route table of `contracts/go/api/api.go`, so `TestAttacks` must gain a case in `attacksRoutes` and include `/api/v1/session` in the revoked/expired/disabled/removed-membership check.
- **S4** — UI: no new copy (`ui.loading` already exists in FR/AR/EN), figures and names keep their `<bdi>` isolation, the 150 KB gzip -9 initial budget from H1-17 stays untouched, no new request leaves the page origin.
- **S5** — Tests: failing test first (Go probe test and `contracts/web/api_test.mjs` probe cases); the browser e2e (`src/web/e2e.mjs`) reloads after sign-in and asserts the list returns without the form; one new Go breakage in `contracts/mutants.sh` and the quoted count raised where it is written (`contracts/test.sh`, `docs/SECURITY.md`, `docs/TESTING.md`, `docs/ARCHITECTURE.md`, `mise.toml`).
- **S6** — Docs (English): `docs/ARCHITECTURE.md` sessions and web-app paragraphs mention the probe and the mount behavior.

## Tasks

- **T1** · S1, S3 · `gps api`: `GET /api/v1/session` (204 with `Cache-Control: no-store` when the cookie names a live session, 401 for missing/malformed/expired/revoked/disabled/unmembered), `TestSession` probe subtest, `TestAttacks` case.
- **T2** · S1, S4 · Web: `restoreSession` in `src/api.ts`, mount probe with a localized loading state in `src/App.tsx`, `api_test.mjs` load cases.
- **T3** · S5, S6 · e2e reload assertion, Go mutant and count updates, docs.

## Log

- **L1** — Triage of the four open issues (2027-01-02): OMA-1 is bucket C (real bug), verified on `2fe811a` — `App.tsx:59` starts `signedIn` false, `contracts/go/api/api.go:52-58` registers only POST and DELETE `/api/v1/session`. Omar picked OMA-1 as the first task.
- **L2** — Design: the probe answers `204 No Content` with `Cache-Control: no-store`; no user or organization body is invented because the UI only needs yes/no and the organization already lives in the session row. It calls `security.session_org(token_hash)` and reads nothing else, so hard limit 4 stays satisfied and no migration is added.
- **L3** — UI: while the probe is in flight the app renders `ui.loading` instead of the form, so a valid session never flashes the sign-in screen; a network error or a 5xx falls back to the form (never assumes signed in).
- **L4** — Verified: the new Go probe subtest failed with 405 before the handler; `TestSession|TestAttacks|TestWeb` green after; `pnpm test` 47/47 (3 new); `pnpm run e2e` passes with the reload assertion and fails when the probe is removed; `mise run test-all` green: 126 permissions OK, go tests with races OK, 80 of 80 intentional breakages detected (418 s), texts 783/783, lint 0 issues.
