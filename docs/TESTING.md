# Testing

24 December 2026 · Latest results: [VERIFICATION.md](VERIFICATION.md)

---

## 1. The suite

```bash
mise run lint        # static quality: Go lint, file size, suppressions (no database)
mise run test        # before every commit
mise run test-all    # before closing a task
```

Prerequisites come from `mise install`: Go 1.27.5, Node 26, pnpm, uv, golangci-lint 2.16.0 and Python 3.14 (`python3`) with PostgreSQL 18.7 or 17.12.

`test.sh` also runs by hand: `cd contracts && mise exec -- ./test.sh --todo`. mise sets the stack and the `[env]` (`PG_BIN`, `PG_DSN`, `PG_CTL`).

| Step | What it proves | Time |
|---|---|---:|
| JSON contract | 12 checks; 8 are errors it must reject | 1 s |
| FR/AR/EN texts | 583 checks: plurals, numbers, times and isolation | 1 s |
| Packages | Age, hash and origin of 107 packages in `supply/lock` and `web`, 2 in `ui` and 19 in Go | 4 s; the first time, 26 s |
| Web dependencies, build and tests | `contracts/web`: frozen install, Vite build and `node --test` (freshness, bidi, i18n, CSP, 150 KB budget) | ~5 s |
| Go lint | `golangci-lint` with `contracts/go/.golangci.yml`: 0 issues | 2–5 s |
| Quality limits | File size (500 lines) and suppression comments | < 1 s |
| Permissions | 126 tests of isolation, session, sign-in, session organization, history and alerts, log, raw retirement and rules | 9–12 s |
| Core and ingestion | ACK, cuts, duplicates, rules engine, `gps rules` and live assets, with real PostgreSQL | 1–2 min |
| Data races (`--todo`) | The above, with Go's detector | 40 s |
| 85 breakages (`--todo`) | Tests fail when they should | 60 s |

It uses a disposable database on port 5544. **Everything runs in series:** two at once give false failures.

**What CI runs:** `ci.yml` runs `mise run test` on PostgreSQL 18.7 for pushes to `main` and pull requests, and can be dispatched by hand (`workflow_dispatch`). `nightly.yml` runs `mise run test-all` on both PostgreSQL 18.7 and 17.12 (`fail-fast: false`, so one version does not cancel the other) and uploads each run's log as an artifact kept 7 days. PostgreSQL 17.12 is a nightly variant, not a supported floor unless it stays green.

---

## 2. Database for development

`test.sh` deletes its database when it finishes. To run single tests another one is needed, on port **5440**, which mise creates and starts in `.gps-pg/` (ignored by git) and already exports as `PG_DSN` and `PG_CTL`:

```bash
mise run db          # creates .gps-pg/ if it does not exist and starts it
mise run db-stop     # stops it
```

**Development only:** it has no password. The tests stop and start it (`PG_CTL`), and delete the `test_permissions` database. Do not store anything in it. The first time, the database is born empty: [section 3](#3-run-a-single-part) starts with `test_permissions.py`, which applies the migrations in `sql/migrations/`. Migrations are compatible by default; one that older binaries cannot tolerate declares `-- compatibility: incompatible` in its SQL, and `gps migrate` records that mark in `schema_migration` (DL-41).

---

## 3. Run a single part

From `contracts/`, with the database from section 2. If the shell is not activated by mise, prefix each command with `mise exec --`.

| Part | Command |
|---|---|
| Permissions. **Goes first:** it creates the database the others use | `uv run sql/test_permissions.py "host=127.0.0.1 port=5440 user=postgres"` |
| Core, without database | `cd go && go test .` |
| One test with database | `cd go && go test -count=1 -v -run TestDatabaseStopped ./pg` |
| Migrations (lock, hash, rollback) | `cd go && go test -count=1 -v -run TestMigrate ./cmd/gps` |
| Measure the rate | `cd go && go test -count=1 -v -run 'TestCatchUpRate\|TestMultipleDecoders' ./pg` |
| Random inputs, 90 s | `cd go && go test -run '^$' -fuzz FuzzDecode -fuzztime 90s .` |
| Go lint | `cd go && golangci-lint run ./...` |
| Quality limits | `python3 quality/check_limits.py` |
| PR size budget by review category (DL-44), informational in CI | `python3 quality/pr_size.py` |
| Go vulnerabilities | `cd go && go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...` |
| Package vulnerabilities | `cd supply/lock && pnpm audit` |
| Texts | `node ui/verify_texts.mjs` |
| Web app | `cd web && pnpm install --frozen-lockfile --ignore-scripts && pnpm run build && pnpm test` |

With `NO_COST=1`, the permissions test skips timing measurements.

---

## 4. Writing a test

1. **Test first, and make it fail.** If it is born green, it proves nothing.
2. The name states the rule: `TestOldDataDoesNotOverwriteState`, not `TestCase3`.
3. **No fixed dates.** They are counted from today. The previous suite expired on 1-1-2027.
4. Tests run against real PostgreSQL, not a simulated one.
5. The data is made up. IMEI: `35630704244` + 4 digits. MAC: `7CD9F40000` + 2.
6. If the rule protects data or isolation, add its breakage to `mutants.sh` and raise the number in `test.sh`.

**Required cases depending on what you change**

| Change | Minimum case |
|---|---|
| Table with customer data | Another company reads, inserts, updates and deletes: 0 rows |
| HTTP route | Foreign id = non-existent id. Revoked session = 401 |
| Decoder | Official frame, truncated frame, error value and `FuzzDecode` |
| Rule | Gap, restart mid-way, late data and oscillation at the boundary |
| Text | The three languages and the six Arabic plurals |
| Web app | Freshness thresholds from `server_now` + monotonic clock, expired `—` plus last valid time, `lang`/`dir` together, FR/AR/EN, no inline script/style and 150 KB gzip -9 budget |
| Periodic task | Twice in a row and with the clock ahead |

---

## 5. When a test fails

- **Never** weaken the test. Fix the code or explain why the test is wrong.
- `FAIL package age and hash`: wait until the package is 7 days old. Only a security patch goes to [exceptions.txt](../contracts/supply/exceptions.txt), with a reason and an expiry. In Python the wait is enforced by `UV_EXCLUDE_NEWER=7 days` in `mise.toml`.
- `AdminShutdown` or dropped connections: another suite is running.
- Fails once and then passes: it is a failure, not bad luck. Repeat it with `-count=20` and `-race`.

---

## 6. The clock in the future

Checks that nothing expires. Done on 24-12-2026 with [futuro.sh](../evidencias/2026-12-24/futuro.sh): it advances PostgreSQL's clock with `libfaketime` and Go's with a modified copy of its library. It must be repeated when partitions, retention or sessions change.

## 7. With the real GPS

The nine tests and their order are in [QUESTIONS.md](QUESTIONS.md#3-what-still-needs-testing). Each capture is stored as a permanent case, **changing the IMEI, the MAC and the coordinates first**, and recalculating the CRC.

---

## 8. Web app

The React app lives in `contracts/web` with the versions pinned in `contracts/supply/lock/package.json` (React 19.3.1, Vite 8.4.4, TypeScript 7.0.2 and the TanStack/MapLibre set for later tasks). `pnpm test` runs `node --test *_test.mjs`; there is no browser test runner dependency. It covers the card, 24 h history with gaps, alerts and "I'm on it" acknowledge as pure functions. `pnpm run e2e` (`contracts/web/e2e.mjs`) adds a real-browser check without any package: it builds the app, creates one disposable database from `PG_DSN`, runs the real `gps api` binary and drives headless Google Chrome over the DevTools Protocol with Node's built-in WebSocket, keyboard only, from sign-in to the alert card and "I'm on it" acknowledgement, asserting the gaps are rendered as gaps; it skips cleanly when `PG_DSN` is unset or Chrome is absent. CI runs `pnpm test`, not e2e (no browser there). `pnpm run e2e -- map` runs the H1-19 map scenario (`contracts/web/e2e_map.mjs`, sharing the CDP/DB helpers in `e2e_harness.mjs`): with the real `map/algeria.pmtiles` present it asserts only same-origin requests, Arabic place labels rendered (`name:ar`), the OpenStreetMap attribution, keyboard camera movement, a reload keeping camera and selection from the URL hash, and a blocked map file leaving the asset list usable; it skips cleanly when `PG_DSN`, Chrome or the map file is absent (CI has none of the map data). Map unit coverage lives in `contracts/web/map_test.mjs` (hash round-trip, style without external hosts, Arabic font stack and label field, keyboard camera, failure message); the Go side is `TestWeb` in `contracts/go/cmd/gps/web_test.go` (Range 206, 404 for other `/map/*` and a missing file, CSP additions) with a tiny fixture through `GPS_MAP_FILE`. It checks freshness thresholds from `server_now` plus the monotonic clock, the expired `—` with last valid time, `lang`/`dir` together, FR/AR/EN lookup, no Unicode bidi controls in DOM text, the API sign-in errors, the built `index.html` without inline script/style/`style=`, and the 150 KB compressed budget with gzip -9.

```bash
cd contracts/web
pnpm install --frozen-lockfile
pnpm run build
pnpm test
```

`contracts/test.sh` runs the same frozen install, build and tests before the Go tests, so `TestWeb` sees the built `contracts/web/dist`. `mise run quick` stays free of pnpm. The full check for the Go side is:

```bash
cd contracts/go && go test -count=1 -v -run TestWeb ./cmd/gps
```
