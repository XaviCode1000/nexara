# h1-18-card-alert

Feature: H1-18 Card and alert · Scope: `contracts/web/**`, `contracts/ui/messages.json`, `contracts/ui/mockup.html`, `contracts/test.sh`, `contracts/mutants.sh`, `docs/**`, `odd/tasks/h1-18-card-alert.md` · Worktree: `/home/xavi/Proyectos/nexara-wt/feat/h1-18-card-alert`, branch `feat/h1-18-card-alert`, base `0a6d45e` · Date: 2026-12-30

## Specs

- **S1** — `docs/BACKLOG.md` §H1-18 verbatim:
  **Do:** asset card with its sensors one by one, 24 h history and "I'm on it".
  **Acceptance:** two taps from the alert to "I'm on it". Operated with the keyboard only. Gaps are shown as gaps.
  ```bash
  cd web && pnpm test && pnpm run e2e
  ```
- **S2** — Depends on H1-14 (history + alerts API) and H1-17 (web app) merged on `origin/main`: `GET /api/v1/assets/{id}/readings?from=&to=` (max 24 h), `GET /api/v1/alerts`, `POST /api/v1/alerts/{id}/acknowledge` (requires `Origin`, `write` role, saves `acked_by`/`acked_at` once).
- **S3** — Same dependency policy as H1-17: only the exact versions in `contracts/supply/lock/package.json` may be used (`react 19.3.1`, `react-dom 19.3.1`, `@tanstack/react-query 5.108.7`, `@tanstack/react-router 1.171.0`, `@tanstack/react-table 9.3.1`, `maplibre-gl 6.22.0`, `pmtiles 4.5.0`, `typescript 7.0.2`, `vite 8.4.4`). No new dependency (no vitest/jsdom/playwright/@types/react). `pnpm test` = `node --test` over `*_test.mjs`. `pnpm run e2e` must exist as a script and be runnable with the local tooling (browser automation via the installed Chrome/gentle-browser or a documented local path), never adding packages.
- **S4** — UI acceptance, per S1:
  - Asset list → one tap/keyboard activation opens the asset card; card lists sensors one by one with value, freshness and last valid.
  - From an alert: two taps (alert → asset card → "I'm on it") to acknowledge (`POST /api/v1/alerts/{id}/acknowledge`); keyboard only (real `<button>`s, visible focus, Enter/Space, no mouse-only handlers).
  - 24 h history chart/table from `GET /api/v1/assets/{id}/readings`; gaps returned by the API are rendered as gaps (never interpolated as readings).
  - FR/AR/EN texts from `contracts/ui/messages.json`; `lang`/`dir` together; figures/times/plates/names isolated with `<bdi>` as in H1-17; 40 px min targets.
  - History and alerts are polled with the same server-clock freshness rules (no phone clock).
- **S5** — `contracts/test.sh` includes the new `pnpm` steps as needed (`pnpm test`, and the e2e script where feasible without a browser in CI — document what CI runs). Mutant count updated where quoted (78 today if new Go mutants are added; none expected if no Go change).
- **S6** — Docs (English): `docs/BACKLOG.md` H1-18 **Implemented** note; `docs/ARCHITECTURE.md`, `docs/TESTING.md` for the card/history/e2e commands. Never edit `mise.toml`, `mise.lock`, `contracts/go/.golangci.yml`, `contracts/quality/`, migrations.
- **S7** — Worker discipline: DB-backed commands wrapped in `flock -o /tmp/nexara-db-suite.lock bash -c '<command>'`; 500-line limit for `.ts/.tsx/.mjs`; no suppression comments; report changed files, exact commands, which `S#` covered. Parent owns commit, native review, PR and merge.

## Tasks

- **T1** · S1, S3, S4 · Web: routing/navigation to the asset card, sensors one by one, 24 h history with gaps, "I'm on it" acknowledge flow, keyboard-only operation, new `messages.json` keys (FR/AR/EN), `*_test.mjs` tests.
- **T2** · S1, S3, S4 · `pnpm run e2e` script and its scenario (two taps alert → "I'm on it"; keyboard navigation; gaps shown).
- **T3** · S5, S6 · `contracts/test.sh` steps, docs, feature doc Log.

## Log

- **L1** — BACKLOG H1-18: see S1. Worktree `feat/h1-18-card-alert` cut from `origin/main` `0a6d45e` after H1-17 merged (PR #42); split agreed with peer session `01a2b9f5-f6fc-77cc-99b8-4de03013914d`: this session owns H1-18 then H1-19.
- **L2** — Design decisions by the parent before delegation:
  - **Routing**: `@tanstack/react-router` is pinned in `contracts/supply/lock` but unused, and the card is the only second view H1-18 needs, so the card is a state-selected view inside `App.tsx` (`selectedAssetId`, `selectedAlertId`) with the URL hash `#/asset/<id>` kept in sync via `history.replaceState` (no new dependency, no router install). No need to use react-query/react-table either.
  - **e2e**: no browser test runner exists and no test dependency may be added. `pnpm run e2e` = `node e2e.mjs`: it builds `contracts/web/dist`, creates a scratch PostgreSQL database from `PG_DSN` (the `migrate` CLI of `gps`, user `app_api`), seeds org/user/asset/sensors/readings with a >90 s gap and an open alert through the `migrate` SQL connection as `postgres`, starts the real `gps api` binary on `127.0.0.1:0` with `GPS_ORIGIN`, and drives headless `/usr/bin/google-chrome` over the DevTools Protocol (Node 26 global `WebSocket`, `--remote-debugging-port`, `--headless=new --no-sandbox --disable-gpu`) to sign in, run the keyboard-only flow (Tab/Enter/Space, two activations from the alert row to "I'm on it") and assert the gaps are rendered as gaps. It must SKIP with a clear message when `PG_DSN` is unset or Chrome is missing, never fail for those reasons, and never add anything to `pnpm-lock.yaml`. It is NOT added to `contracts/test.sh` (CI has no browser) but documented in `docs/TESTING.md`; `contracts/test.sh` keeps running `pnpm test`.
  - **Tests in `pnpm test`** (pure functions, `node --test` on `*_test.mjs`, no DOM): readings → history model with gaps preserved, alert acknowledge payload/error handling, card view markup (sensors one by one, history gaps as gaps, ack button label `ui.acknowledge`), keyboard-reachable markup (real `<button>`/`<a>` elements, no `onMouseDown`-only), new i18n keys FR/AR/EN, `<bdi>` isolation of numbers/names. Existing 24 tests must keep passing (update only if the card changes existing markup on purpose, never weaken).
  - **Files ≤ 500 lines** (`.ts/.tsx/.mjs`), no suppression comments; start the card in a new `contracts/web/src/card.ts` so `App.tsx` and `view.ts` stay under the limit.
  - New `contracts/ui/messages.json` keys in FR/AR/EN with identical `{vars}`; then `node contracts/ui/verify_texts.mjs` (653/653 today → new total) and `mise run mockup` must pass; `contracts/ui/mockup.html` regenerated.
  - `GET /api/v1/alerts` returns notices with `id` (the notice id used by `POST /api/v1/alerts/{id}/acknowledge`), plus `acked_at`/`acked_by`; `GET /api/v1/assets/{id}/readings` needs `from`/`to` RFC3339 and max 24 h; the card fetches `to = server_now` (from the last live response) and `from = to - 24h`.
  - The alert list must be reachable from the list view (one activation), show open alerts with the asset, and open the asset card with the alert highlighted so "I'm on it" is the second activation.
- **L3** — No Go change expected (routes and responses already exist from H1-14/H1-15): no new mutants, breakages stay at 78. If a Go change turns out to be needed, stop and report to the parent instead of editing `contracts/go/**` (not in the worker's surfaces).
- **S8** — Keyboard-only acceptance: every interactive element is a native `<button>` or `<a href>`, has a visible focus outline, works with Enter and Space, the alert row is reachable by Tab, the asset card opens with one activation, and "I'm on it" is the second activation (`POST /api/v1/alerts/{id}/acknowledge` with credentials same-origin) and shows the acknowledged state without a reload.
- **S9** — Gaps: `sensors[].gaps` returned by the readings endpoint are rendered as explicit gap segments/labels (style class `gap` and an accessible label, never a line joining points across a gap; no interpolated reading).
- **S10** — `pnpm run e2e` script as described in L2, covering: sign-in, keyboard-only navigation to the alert row, two activations to acknowledge, and gaps shown.
- **S11** — `pnpm run build` still succeeds and the built HTML has no inline script/style, CSP unchanged, bundle budget test still passes (card adds to the initial bundle; keep it under 150 KB gzip; if close, note the numbers).

## Tasks (extension)

- **T4** · S4, S8, S9, S11 · Card view + history with gaps + alert list + acknowledge flow in `contracts/web/src/**`, new i18n keys, pure-function tests in `contracts/web/*_test.mjs`.
- **T5** · S10 · `contracts/web/e2e.mjs` + `package.json` `e2e` script.
- **T6** · S5, S6 · docs (`BACKLOG.md` Implemented note, `ARCHITECTURE.md`, `TESTING.md`), `mise run mockup`, `verify_texts`, focused checks report.
- **L4** — Worker `myabm7ce-2-gtyo` wrote T4–T6 files then hit provider `429 rate_limit` before reporting; parent verified and finished: `pnpm test` 38/38 pass, `pnpm run build` 75.86 KB gzip JS (index 0.39 + css 1.28 gzip), `node contracts/ui/verify_texts.mjs` 776/776, `mise run mockup` regenerated `contracts/ui/mockup.html`, `mise run lint` 0 issues + quality limits OK, file sizes all < 500 (`App.tsx` 362, `card.ts` 317, `e2e.mjs` 407). Parent fixed one e2e selector bug (`cls.includes('ack')` matched the `back` button once the Tab order reached it, so Space closed the card; now exact class list token match for `ack` and `alert-row`). E2E verified green against a temp PG on port 5449: `e2e ok: keyboard-only alert -> card -> "I'm on it" acknowledged; 3 gaps rendered with class gap`. Docs updated by parent (BACKLOG Implemented, ARCHITECTURE, TESTING). Remaining parent step: full `flock -o mise run test`, commit, native review, PR, merge.
