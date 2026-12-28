# milestone-1-remaining

Feature: Milestone 1 remaining (H1-07 … H1-20), one PR per task in dependency order · Scope: `contracts/**`, `docs/**`, `odd/tasks/**` · Date: 2026-12-28

## Specs

- **S1** — User: "encargate de organizar la implemetacion lo que queda pendiente de Milestone 1 — pendiente (en orden de dependencias) en pr's separadas y bien organizadas"
- **S2** — `docs/BACKLOG.md` How to use it: "One at a time and in order. A task is done when its check passes **and** `./test.sh --todo`."
- **S3** — `docs/BACKLOG.md` §Milestone 1 dependency table: H1-07 ← 06 · H1-08 ← 04 · H1-09 ← 06 · H1-10 ← 04 · H1-11 ← 09, 10 · H1-12 ← 04 · H1-13 ← 09, 12 · H1-14 ← 11, 13 · H1-15 ← 14 · H1-16 ← 01 · H1-17 ← 13, 16 · H1-18 ← 14, 17 · H1-19 ← 17 · H1-20 ← all.
- **S4** — `AGENTS.md`: "One PR is one self-contained change (DL-44). Run `mise run size` before opening it: `code` warns at 300 lines and blocks at 400, `tests` 500/900, `data` 150/300, and their sum (`raw`) 600/1,500"; "Merge with `gh pr merge --squash`, never `--delete-branch`."; "The main checkout stays on `main` and clean: no commits, pulls or new branches there."
- **S5** — H1-07 · Input limits — `docs/BACKLOG.md:121-130` (Do, Acceptance verbatim and check `cd go && go test -run TestLimits ./cmd/gps`).
- **S6** — H1-08 · `gps tasks` — `docs/BACKLOG.md:131-141` (Do, Acceptance verbatim and check `cd go && go test -run TestTasks ./cmd/gps`).
- **S7** — H1-09 · `gps decode` — `docs/BACKLOG.md:142-151` (Do, Acceptance verbatim and check `cd go && go test -run 'TestDecode|TestMultipleDecoders' ./cmd/gps ./pg`).
- **S8** — H1-10 · Rules and incident tables — `docs/BACKLOG.md:152-161` (Do, Acceptance verbatim and check `uv run sql/test_permissions.py "host=127.0.0.1 port=5440 user=postgres"`).
- **S9** — H1-11 · `gps rules` — `docs/BACKLOG.md:162-172` (Do, Acceptance verbatim and check `cd go && go test -run TestRules ./cmd/gps && go test -run 'Test.*(Door|Excursion|Oscillation|Gap)' .`).
- **S10** — H1-12 · Sign in and sign out — `docs/BACKLOG.md:173-183` (Do, Acceptance verbatim and check `cd go && go test -run TestSession ./cmd/gps`).
- **S11** — H1-13 · Live assets — `docs/BACKLOG.md:184-194` (Do, Acceptance verbatim and check `cd go && go test -run TestAssets ./cmd/gps`).
- **S12** — H1-14 · History and alerts — `docs/BACKLOG.md:195-204` (Do, Acceptance verbatim and check `cd go && go test -run 'TestHistory|TestAlerts' ./cmd/gps`).
- **S13** — H1-15 · HTTP attacks — `docs/BACKLOG.md:205-215` (Do, Acceptance verbatim and check `cd go && go test -race -run TestAttacks ./cmd/gps`).
- **S14** — H1-16 · Mockup in real browsers — `docs/BACKLOG.md:216-224` (Do, Acceptance verbatim and check `xdg-open ui/mockup.html`).
- **S15** — H1-17 · React: sign in and list — `docs/BACKLOG.md:225-236` (Do, Acceptance verbatim and check `cd web && pnpm install --frozen-lockfile && pnpm run build && pnpm test`).
- **S16** — H1-18 · Card and alert — `docs/BACKLOG.md:237-243` (Do, Acceptance verbatim and check `cd web && pnpm test && pnpm run e2e`).
- **S17** — H1-19 · Map — `docs/BACKLOG.md:244-254` (Do, Acceptance verbatim and check `cd web && pnpm run e2e -- map`).
- **S18** — H1-20 · The whole chain — `docs/BACKLOG.md:255-266` (Do, Acceptance verbatim and check `for i in 1 2 3; do ./demo.sh || break; done; echo "exit $?"`).
- **S19** — `AGENTS.md` A task is done when: "Its check and `mise run test-all` pass." · "The new test **fails** if the change is removed." · "The documentation matches the code." · "The summary states what changed, what was not tested and what was left out."
- **S20** — `AGENTS.md` Worktrees: "One worktree per task: `mise run start <branch>` creates `../nexara-wt/<branch>` from `origin/main`. One test suite at a time."

## Tasks

One PR per task, no stacking (each PR merges before the next branch is cut). Branch names below are the `mise run start` argument.

- **T1** (S3, S5) — H1-07 input limits: connection caps (total, per IP configurable) and unknown-IMEI cap · branch `feat/h1-07-input-limits` · PR title `feat(ingest): cap connections, per-IP and unknown IMEIs (H1-07)` · commit pending
- **T2** (S3, S6) — H1-08 `gps tasks`: `app_tasks` role, `ensure_partitions` + `retire_raw` daily loop, loud errors · branch `feat/h1-08-gps-tasks` · PR title `feat(tasks): partition and raw retirement loop (H1-08)` · commit pending
- **T3** (S3, S7) — H1-09 `gps decode`: `Store.ProcessNext` loop, lag exposure, idle wait when DB is down · branch `feat/h1-09-gps-decode` · PR title `feat(decode): decoding loop with visible lag (H1-09)` · commit pending
- **T4** (S3, S8) — H1-10 rules and incident tables: migration with `rule`, `rule_state`, `incident`, `notice` + RLS + permission matrix case · branch `feat/h1-10-rules-tables` · PR title `feat(db): rule, rule_state, incident and notice tables with RLS (H1-10)` · commit pending
- **T5** (S3, S9) — H1-11 `gps rules`: `Rule.Step` and `Replay` per sensor in order with persisted state · branch `feat/h1-11-gps-rules` · PR title `feat(rules): run rules per sensor with replay (H1-11)` · commit pending
- **T6** (S3, S10) — H1-12 sign in and sign out: `gps api` with `POST/DELETE /api/v1/session`, throttling, `__Host-` cookie, test-user command · branch `feat/h1-12-session` · PR title `feat(api): sign in and sign out with session cookies (H1-12)` · commit pending
- **T7** (S3, S11) — H1-13 live assets: `GET /api/v1/assets` per `live.example.json`, one open_request transaction, reject foreign `org_id` · branch `feat/h1-13-live-assets` · PR title `feat(api): live assets endpoint (H1-13)` · commit pending
- **T8** (S3, S12) — H1-14 history and alerts: readings, alerts list and acknowledge with audit rows · branch `feat/h1-14-history-alerts` · PR title `feat(api): history, alerts and acknowledge (H1-14)` · commit pending
- **T9** (S3, S13) — H1-15 HTTP attacks: every registered route walked with a foreign-company session · branch `feat/h1-15-http-attacks` · PR title `test(api): cross-company attack suite over every route (H1-15)` · commit pending
- **T10** (S3, S14) — H1-16 mockup in real browsers: Arabic bidi screenshots in Chrome, Firefox and Safari; result in `DECISIONS.md` · branch `docs/h1-16-mockup-browsers` · PR title `docs(ui): bidi result in real browsers (H1-16)` · commit pending
- **T11** (S3, S15) — H1-17 React sign in and list: `contracts/web`, i18n FR/AR/EN, CSP, served by `gps api` · branch `feat/h1-17-web-signin-list` · PR title `feat(web): React sign in and asset list (H1-17)` · commit pending
- **T12** (S3, S16) — H1-18 card and alert: asset card, sensors, 24 h history, "I'm on it", keyboard, e2e · branch `feat/h1-18-web-card-alert` · PR title `feat(web): asset card and alert acknowledge (H1-18)` · commit pending
- **T13** (S3, S17) — H1-19 map: MapLibre + Algeria PMTiles served by `gps api`, no external requests · branch `feat/h1-19-web-map` · PR title `feat(web): offline map with MapLibre and PMTiles (H1-19)` · commit pending
- **T14** (S3, S18) — H1-20 the whole chain: `demo.sh`, three green runs, evidence, tag `v0.1.0` · branch `feat/h1-20-whole-chain` · PR title `feat(demo): whole chain demo and v0.1.0 tag evidence (H1-20)` · commit pending

Route: one task at a time in the listed order. Each task is its own worktree, its own work-unit commit and its own PR, merged with `gh pr merge --squash` before the next branch is cut (S2, S4, S20). Per-task feature documents `odd/tasks/h1-07-*.md` … `odd/tasks/h1-20-*.md` quote the BACKLOG section verbatim and carry that task's evidence.

Deferred, not in this chain (non-blocking H1-04 review follow-ups, `docs/BACKLOG.md` §Follow-ups from the H1-04 review): R3-001, R3-002, R4-001, R4-002, R4-003.

## Log

- **L1** — User request verbatim:

````text
encargate de organizar la implemetacion lo que queda pendiente de Milestone 1 — pendiente (en orden de dependencias) en pr's separadas y bien organizadas
````

- **L2** — State before this plan: `main` at `3b946aa`, clean; H1-01 … H1-06 merged; PR #29 (`ci/codeql-advanced-setup`) open and out of this chain; `contracts/web` empty; `contracts/sql/migrations` has `0001_schema.sql` and `0002_db_closure.sql`; open questions in `docs/QUESTIONS.md` do not block any H1-07 … H1-20 task.
