# h1-19-web-map

Feature: H1-19 Map · Scope: `contracts/web/**`, `contracts/go/api/**`, `contracts/go/cmd/gps/**`, `contracts/ui/messages.json`, `contracts/ui/mockup.html`, `contracts/mutants.sh`, `contracts/test.sh`, `docs/**`, `map/README.md`, `odd/tasks/h1-19-web-map.md` · Worktree: `/home/xavi/Proyectos/nexara-wt/feat/h1-19-web-map`, branch `feat/h1-19-web-map`, base `6c7a69a` · Date: 2026-12-30

## Specs

- **S1** — `docs/BACKLOG.md` §H1-19 verbatim:
  **Do:** MapLibre with a PMTiles file of Algeria served by `gps api`.
  **Acceptance**
  - No request goes out to another domain.
  - Arabic labels legible and properly joined.
  - Refreshing does not move the map or the selection. If the map fails, the list continues.
  ```bash
  cd web && pnpm run e2e -- map
  ```
- **S2** — Depends on H1-17 (web app + static serving) and H1-18 (asset card) merged on `origin/main`. Same dependency policy as H1-17/H1-18: only the exact versions in `contracts/supply/lock/package.json` may be used (`maplibre-gl 6.22.0`, `pmtiles 4.5.0` are already pinned). No new dependency, no new `pnpm-lock.yaml` entry. `pnpm test` = `node --test *_test.mjs`.
- **S3** — Map data (already obtained and documented, not committed): `map/algeria.pmtiles` (543 703 998 bytes, sha256 `6ecdc20e128de48883324e799498606ce838920bf42d763101e388dab5c3b38f`), Protomaps build `20261230`, Algeria bbox `-8.68,18.95,12.0,37.1`, zoom 0–14, layers `earth`, `water`, `roads`, `places`, `boundaries`, `landuse`; `places` carries `name:ar`/`name:fr`/`name`. `*.pmtiles` is git-ignored (`.gitignore:11`); `map/README.md` records provenance and download command. The map data lives outside git; CI and fresh clones have no file, so the map must degrade gracefully (S5).
- **S4** — `gps api` serves the PMTiles file at `GET`/`HEAD /map/algeria.pmtiles` from the same origin:
  - Discovery like `webDistDir()` in `contracts/go/cmd/gps/api.go` (walk up for `map/algeria.pmtiles`), plus optional `GPS_MAP_FILE` override for tests; no new required environment variable.
  - Range requests (206 Partial Content, `Accept-Ranges: bytes`, `Content-Range`) via `http.ServeContent` so PMTiles reads only the header/ranges it needs, `Content-Type: application/octet-stream`, `Cache-Control` public and bounded; missing file → 404 (never the SPA index).
  - Any other `/map/*` path → 404 (never the SPA index). `/map/algeria.pmtiles` is a static file, not an `/api/v1/` route, so `Server.routes()` is untouched.
  - CSP (`contracts/go/api/web.go:13`) gains only what MapLibre needs to run off the same origin (`worker-src 'self' blob:`); it must keep no `unsafe-inline` and no `unsafe-eval` (H1-17 invariant). Update every doc that quotes the CSP string.
  - `TestWeb` in `contracts/go/cmd/gps/web_test.go` covers the map route with a small temp fixture file (`GPS_MAP_FILE`): 200/206 Range with exact bytes, 404 for missing file and for `/map/other`, SPA fallback still serving `/assets/...` and `/`. Add Go mutant(s) for the map route (e.g. map path falling through to the SPA index) and raise the quoted mutant count in `contracts/test.sh` and docs.
- **S5** — Web map (`contracts/web/src/map.ts` + integration in `App.tsx`, files ≤ 500 lines):
  - New "Map" tab (`ui.map` key) next to Assets/Alerts. The map uses MapLibre 6.22.0 with the `pmtiles` protocol over `pmtiles://<same-origin>/map/algeria.pmtiles`; its style is defined in code with no external URLs: no remote glyphs, sprites, tiles or fonts. `glyphs` is omitted on purpose: MapLibre ≥ 5.11 falls back to local TinySDF rendering using local fonts, so set `text-font` to a local Arabic-capable stack (e.g. `["Noto Sans Arabic", "Noto Naskh Arabic", "sans-serif"]`) and `text-field` preferring `name:ar`, then `name:fr`, then `name`. Every runtime request (tiles, style, fonts, workers) must stay on the page origin (or `blob:`/`data:`).
  - Visible `© OpenStreetMap contributors` attribution (MapLibre `AttributionControl` `customAttribution`), keyboard/pointer operable.
  - Arabic labels legible and properly joined: places layer renders `name:ar` with the Arabic-capable font stack; MapLibre 6.22 shapes Arabic natively. Proven with a real headless-Chrome screenshot saved as evidence (`evidencias/2026-12-30/h1-19/`, e.g. `chrome_map_ar.png`, plus `captures.log`) that the parent reviews.
  - State in the URL hash (replacing only, no router dependency): while on the map view the hash records view=map, map center/zoom and the selected asset when a card/selection is open. Refreshing restores the same center, zoom and selection (same tile requests before and after; the card still open). Existing `#/asset/<id>` hashes keep working.
  - Failure degradation: if the map data fails to load (missing file, HTTP error, network blocked), the map panel shows a localized FR/AR/EN error message (`messages.json`) and the asset list on the same view keeps rendering and working.
  - The map view shows the asset list (so a failure never hides it and selecting an asset keeps the selection).
- **S6** — `pnpm run e2e -- map` (`contracts/web/e2e.mjs` gains a `map` scenario; no new dependency): real `gps api`, real PostgreSQL, real `map/algeria.pmtiles`, headless `/usr/bin/google-chrome` over CDP. Asserts:
  1. every network request host is the page origin (no other domain), ignoring `blob:`/`data:` and CDP-internal URLs;
  2. the map loads (canvas present, places symbol layer with `name:ar`), attribution text visible;
  3. no console/page errors from CSP (worker runs);
  4. keyboard interaction on the map moves it (hash changes), reload restores the same tile requests and the same open selection;
  5. when `/map/algeria.pmtiles` is blocked/fails, the localized map error appears and the asset list still renders.
  The scenario SKIPs cleanly with a clear message when `PG_DSN` is unset, Chrome is missing, or `map/algeria.pmtiles` is absent (CI); `contracts/test.sh` keeps running `pnpm test` only and documents what CI covers. The existing H1-18 e2e (`pnpm run e2e`) must keep passing.
- **S7** — Pure-function tests in `pnpm test` (`map_test.mjs`, existing 38 tests keep passing): map hash parse/serialize round-trip (center/zoom/selection, legacy `#/asset/<id>`), style builder contains no external host, places layer uses `name:ar` with the Arabic font stack, attribution string present, error state message, new `messages.json` keys FR/AR/EN.
- **S8** — Docs (English): `docs/BACKLOG.md` H1-19 **Implemented** note and mutant count; `docs/ARCHITECTURE.md`, `docs/TESTING.md`, `docs/SECURITY.md` (CSP string, map data, e2e map command). `node contracts/ui/verify_texts.mjs` and `mise run mockup` must pass; `contracts/ui/mockup.html` regenerated. Never edit `mise.toml`, `mise.lock`, `contracts/go/.golangci.yml`, `contracts/quality/`, migrations, or `.gitignore` (already ignores `*.pmtiles`).
- **S9** — Worker discipline: DB-backed commands wrapped in `flock -o /tmp/nexara-db-suite.lock bash -c '<command>'`; 500-line limit for `.ts/.tsx/.mjs`; no suppression comments; report changed files, exact commands, which `S#` covered, and what CI cannot cover. Parent owns commit, native review, PR and merge.
- **S10** — Evidence for S5/S6: `contracts/web/e2e.mjs` supports `E2E_SHOTS=<dir>` to write the map screenshot next to `captures.log`; the parent runs the map e2e against the real `gps api` + `map/algeria.pmtiles` and stores the screenshot in `evidencias/2026-12-30/h1-19/`.

## Tasks

- **T1** · S4 · `gps api`: discover and serve `/map/algeria.pmtiles` with Range support, 404 for missing/other map paths, CSP `worker-src 'self' blob:`, `TestWeb` map subtests with `GPS_MAP_FILE`, Go mutant(s) and count updates.
- **T2** · S5, S7 · Web: `map.ts` (style, protocol, error state, hash persistence), Map tab + asset list in `App.tsx`, CSS, new `messages.json` keys FR/AR/EN, `map_test.mjs` tests, regenerate mockup.
- **T3** · S6, S10 · `e2e.mjs -- map` scenario + `E2E_SHOTS` screenshot; run it against the real map file and store evidence under `evidencias/2026-12-30/h1-19/`.
- **T4** · S8, S9 · Docs (`BACKLOG`, `ARCHITECTURE`, `TESTING`, `SECURITY`), `contracts/test.sh` if needed, feature doc Log; parent verifies and commits.

## Log

- **L1** — BACKLOG H1-19: see S1. Worktree `feat/h1-19-web-map` cut from `origin/main` `6c7a69a` after H1-18 merged (PR #44). Human ordered H1-19 next in this session (split with peer `01a2b9f5-f6fc-77cc-99b8-4de03013914d`: this session owns H1-16→H1-19).
- **L2** — Human decision (option 1): obtain the Algeria PMTiles extract locally (done before delegation): Protomaps build `20261230`, `--bbox=-8.68,18.95,12.0,37.1 --maxzoom=14`, 543 703 998 bytes, sha256 `6ecdc20e128de48883324e799498606ce838920bf42d763101e388dab5c3b38f`, stored at `map/algeria.pmtiles` (git-ignored); `go-pmtiles` was built with `go install github.com/protomaps/go-pmtiles@v1.31.2` into `/tmp/pmtiles-bin` because `ubi` was removed from mise and `aqua` is unavailable. `mise.toml` not edited.
- **L3** — Parent design decisions:
  - Glyphs: Protomaps `basemaps-assets` ships only Latin/Devanagari glyph PBFs and fetching fonts from other domains is forbidden, so the style omits `glyphs` and relies on MapLibre 6.22's local TinySDF fallback with local fonts (`Noto Sans Arabic`/`Noto Naskh Arabic` exist on this host); labels prefer `name:ar`, and Arabic shaping is native in MapLibre ≥ 6.9. No glyph server, no external URL.
  - Serving: `http.ServeContent` on `/map/algeria.pmtiles` gives Range/HEAD semantics without new code; discovery mirrors `webDistDir()`; optional `GPS_MAP_FILE` lets `TestWeb` use a tiny fixture so CI needs no 543 MB file. CSP addition limited to `worker-src 'self' blob:`; `unsafe-inline`/`unsafe-eval` remain forbidden.
  - Map view = Map panel + the existing asset list on the same tab so a map failure never hides the list; view, center/zoom and selected asset live in the URL hash (replacing only) so refresh restores them.
  - e2e: `pnpm run e2e -- map` reuses the H1-18 harness (real `gps api`, PostgreSQL, headless Chrome/CDP, no new dependency); `E2E_SHOTS` writes the Arabic-label screenshot for `evidencias/2026-12-30/h1-19/`; it skips cleanly in CI when PostgreSQL, Chrome or the map file is absent.
  - `contracts/ui/messages.json`: add the map error (and any map strings) keys in FR/AR/EN; `ui.map` already exists.

- **L4** — Implementation (parent inline; the gentle-ai-worker `myafkpvk-4-etot` and an explorer died with provider 429 before writing anything):
  - Go: `contracts/go/api/web.go` gains `serveMap` (`http.ServeContent` on `/map/algeria.pmtiles`, 404 for other `/map/*` and for a missing file, `Cache-Control: public, max-age=86400`), CSP adds `img-src ... blob:` and `worker-src 'self' blob:`; `api.Server.MapFile`; `contracts/go/cmd/gps/api.go` `mapDataFile(lookup)` (GPS_MAP_FILE override, else walk up for `map/algeria.pmtiles`); `startAPIProcess` takes extra env; `TestWeb` gains the map subtest (200 bytes, 206 `bytes 10-19/4096`, 404 other map paths and missing file, never the SPA index); one new breakage in `contracts/mutants.sh` → 79 total, count updated in `contracts/test.sh`, README, docs/ARCHITECTURE, docs/SECURITY, docs/TESTING.
  - Web: `contracts/web/src/map.ts` (style in code with no external host: sources `pmtiles:///map/algeria.pmtiles`, no `glyphs` → local TinySDF, places `text-font` Noto Sans Arabic/Noto Naskh Arabic/sans-serif, `name:ar`/`name:fr`/`name` by language; hash parse/format `#/map&map=lon,lat,zoom&asset=<id>` plus legacy `#/asset/<id>`; `cameraForKey`; attribution string; failure message) and `contracts/web/src/MapView.tsx` (lazy chunk, `setWorkerUrl` to Vite's hashed worker asset, `addProtocol('pmtiles')`, AttributionControl with OSM, keyboard arrows/+/- on a focusable `role="application"` wrapper, `ui.map_error` alert, `__nexaraMap` hook for e2e). `App.tsx`: Map tab, lazy `MapView` under `Suspense`, map panel + asset list + card together, hash persistence. `messages.json` +`ui.map_error` (FR/AR/EN) → 783 of 783 text checks; `mise run mockup` regenerated `contracts/ui/mockup.html`.
  - Bundle: MapLibre and its worker are separate hashed chunks loaded only when the Map tab opens; initial JS 77.95 KB gzip (budget 150 KB).
  - e2e: `contracts/web/e2e.mjs` dispatches `map` to `contracts/web/e2e_map.mjs`; shared CDP/PG/Chrome helpers extracted to `contracts/web/e2e_harness.mjs` (files ≤ 500 lines: e2e.mjs 414, e2e_map.mjs 411, e2e_harness.mjs 137). Green against a temp PostgreSQL: `e2e map ok: same-origin requests only; 2 Arabic place labels (المغرب); attribution; reload kept camera and selection; failed map keeps the list`. Evidence `evidencias/2026-12-30/h1-19/chrome_map_ar.png` shows Arabic place labels joined and legible with the OSM attribution.
  - Note for reviewers: a hash-only navigation does not remount the app (same document); the failure scenario uses a query string to force a real load, and since the Secure cookie does not survive an http reload the scenario signs in again and expects state from the hash alone.
