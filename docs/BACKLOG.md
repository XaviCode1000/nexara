# Tasks

24 December 2026 · Scope: [PRD.md](PRD.md) · Programming rules: [AGENTS.md](../AGENTS.md)

**How to use it**
- One at a time and in order. A task is done when its check passes **and** `./test.sh --todo`.
- Commands are run from `contracts/`. Those that name something that does not exist yet describe what **must exist at the end**.
- Go tests with a database need `PG_DSN` and `PG_CTL`: `mise run db` leaves the development database ready ([detail](TESTING.md#2-database-for-development)).
- `gps` is the new binary: `go/cmd/gps` (DL-32).

---

## Milestone 1

| # | Task | Depends on |
|---|---|---|
| **A** | **Base** | |
| [H1-01](#h1-01--repository-up-and-running) | Repository up and running | — |
| [H1-02](#h1-02--gps-binary-and-configuration) | `gps` binary and configuration | 01 |
| [H1-03](#h1-03--migrations-and-role-passwords) | Migrations and role passwords | 02 |
| [H1-04](#h1-04--close-what-was-left-open-in-the-database) | Close what was left open in the database | 03 |
| **B** | **Data entry** | |
| [H1-05](#h1-05--simulator) | Simulator | 02 |
| [H1-06](#h1-06--gps-ingest) | `gps ingest` | 03, 05 |
| [H1-07](#h1-07--input-limits) | Input limits | 06 |
| [H1-08](#h1-08--gps-tasks) | `gps tasks`: partitions and raw retirement | 04 |
| [H1-09](#h1-09--gps-decode) | `gps decode` | 06 |
| **C** | **Rule** | |
| [H1-10](#h1-10--rules-and-incident-tables) | Rules and incident tables | 04 |
| [H1-11](#h1-11--gps-rules) | `gps rules` | 09, 10 |
| **D** | **API** | |
| [H1-12](#h1-12--sign-in-and-sign-out) | Sign in and sign out | 04 |
| [H1-13](#h1-13--live-assets) | Live assets | 09, 12 |
| [H1-14](#h1-14--history-and-alerts) | History and alerts | 11, 13 |
| [H1-15](#h1-15--http-attacks) | HTTP attacks | 14 |
| **E** | **Interface** | |
| [H1-16](#h1-16--mockup-in-real-browsers) | Mockup in real browsers | 01 |
| [H1-17](#h1-17--react-sign-in-and-list) | React: sign in and list | 13, 16 |
| [H1-18](#h1-18--card-and-alert) | Card and alert | 14, 17 |
| [H1-19](#h1-19--map) | Map | 17 |
| **F** | **Closing** | |
| [H1-20](#h1-20--the-whole-chain) | The whole chain | all |

---

### H1-01 · Repository up and running
**Do:** install what the [README](../README.md) asks for (`mise install`), run the suite on your computer, `git init` and first commit.
**Acceptance**
- A fresh clone passes the suite without touching anything.
- `.env` cannot be uploaded by mistake.
```bash
mise run test-all; echo "exit $?"                                       # exit 0
git clone -q . /var/tmp/clone && (cd /var/tmp/clone && mise run test); echo "exit $?"
touch .env && git check-ignore .env                                     # prints .env
```

### H1-02 · `gps` binary and configuration
**Do:** `go/cmd/gps` with subcommands. Configuration comes only from environment variables, as in [.env.example](../.env.example).
**Acceptance**
- If a required variable is missing, it exits with code 2 and says **which one**, without showing values.
- No log or error contains a password or a whole DSN.
- The core still has no dependencies.
- `gps version` reports version, commit and build date, injected at build time with `-ldflags -X` (DL-41).
```bash
cd go && go test ./cmd/... && go build -o /var/tmp/gps ./cmd/gps
env -i /var/tmp/gps ingest; echo "exit $?"                            # exit 2 and the variable name
```

### H1-03 · Migrations and role passwords
**Do:** `gps migrate` applies `sql/migrations/0001_*.sql`, `0002_*.sql`… 0001 is the current `schema.sql`, which moves to that folder (DL-33). Its path must be updated in `test.sh`, `test_permissions.py` and `mutants.sh`.
**Acceptance**
- Empty database → full schema. Repeating it changes nothing.
- It also works if the `app_*` roles already exist: they are shared by all databases on the server.
- Two at once: one waits for the other. If a file fails, nothing is left half-applied.
- A file already applied and modified afterwards is detected by its hash and stops startup.
- No SQL contains passwords. A role without a password cannot log in over the network.
```bash
cd go && go test -run TestMigrate ./cmd/gps
```

### H1-04 · Close what was left open in the database
**Do:** one migration and fixes in `go/pg/store.go` and `sql/schema.sql`, for the known defects ([list](VERIFICATION.md#4-known-defects-not-fixed)) and DL-42.
**Acceptance**
- `security.open_request` rejects an action that is not in the closed list: `asset.live`, `asset.history`, `alert.read`, `write`, `export`, `admin.permission`, `admin.session`.
- `alert.read` can only read alerts and `write` records "I'm on it"; `alert.read` cannot write (DL-42).
- `app_api`, `app_ingest` and `app_audit` may only connect to the project database.
- Lack of a partition (SQLSTATE 23514) is no longer treated as an "impossible datum": the packet stays pending.
- The stored position is identical to the received one: it is rounded, not truncated.
- Absolute session cap: `expires_at <= least(created_at + interval '90 days', last_seen_at + interval '30 days')`; using a session never extends it past 90 days from sign-in (DL-42).
- Support requires a second factor valid 12 h for every action, including reads; other roles keep it only for `export` and `admin.%` (DL-42).
- A shared permission shows only `position` and `reading` rows with `observed_at >= asset_permission.valid_from`, even if `received_at >= valid_from`; earlier measurements stay invisible (DL-42).
- Each point has its test and its breakage in `mutants.sh`.
```bash
./test.sh --todo
```

### H1-05 · Simulator
**Do:** `go/cmd/simulator`. Reuses the fake GPS from `go/pg/acceptance_test.go`, which moves to a common package.
**Acceptance**
- N devices, with repeatable route and temperature from a seed.
- Scenarios: normal, 2 h without network, sensor error (25000), repeated resend, `0xFF` ping, door open 3 min, 30 min break.
- When it finishes it prints how many records have been acknowledged to it.
- The current tests keep passing with that same code.
```bash
cd go && go test ./internal/simgps ./pg && go run ./cmd/simulator --help
```
**Tier 2 (DL-45, 2026-12-27):** the internal simulator above keeps this acceptance. For realistic development without hardware, [DEV_SIMULATOR.md](DEV_SIMULATOR.md) adds an external emulator (GraphHopper roads in Algeria, Teltonika acquisition policy, offline buffer, Toxiproxy network impairment) under `tools/devsim/`; it never gates CI, except the converter's stdlib unit test (DL-47). EYE temperature (research R02) and FMC130 fidelity (R34: 100 m trigger, 1 h on-stop, 120 s send period, deep-sleep IO suppression) are implemented as a versioned fork patch, `tools/devsim/patches/mb-eye-fmc.patch`; evidence in `evidencias/2026-12-27/devsim-phase3.log`, sources in `evidencias/2026-12-27/gps-simulator-tools.csv`. Phase 4 (2026-12-27) adds pinned gpslint `v0.3.9` capture check/redaction (one hex packet per line) and an optional SUMO FCD -> Codec 8E converter (`tools/devsim/fcd_to_codec8e.py`, `setup-sumo.sh`); evidence in `evidencias/2026-12-27/devsim-phase4.log`. DL-44 follow-up (deferred 2026-12-27): `tools/devsim/patches/mb-eye-fmc.patch` counts as noise in `pr_size.py`, so reported code understates the fork patch (~2x); whether `.patch` files should count as code is an open DL-44 policy decision.

### H1-06 · `gps ingest`
**Do:** the process that listens and uses `contracts.Ingest` with production values: `MaxFrame` 1,300, `SaveFor` 5 s, `Idle` 360 s, 10 s to send the IMEI (DL-35).
**Acceptance**
- `kill -9` in the middle of a load: acknowledged = saved.
- A normal stop finishes saving what it has in hand and exits in less than 10 s.
- A device that only sends pings every 60 s for 30 min stays connected. Today the ping does not renew the deadline.
- The same IMEI on a second connection: the new one wins and it is recorded (CC-8).
```bash
cd go && go test -run TestIngest ./cmd/gps
```
**Implemented** (2026-12-27, separate PR after the devsim tier-2 PR): the `ingest` branch of `cmd/gps` wires `contracts.Ingest` + `pg.Store` with the DL-35 production values and serves until SIGINT/SIGTERM (stop accepting, drain in-flight saves up to 5 s, then close live connections; `kill -9` stays acknowledged=saved by construction, CC-8). Same-IMEI takeover lives in `cmd/gps/tracker.go` (new connection wins, takeover recorded, clone alert on flapping). Contracts fixes: pings renew the idle deadline in `readFrame`, and the IMEI handshake has its own timeout (`Ingest.ImeiTimeout`, 0 falls back to `Idle`). Tests: `TestIngestGracefulStopFinishesSave`, `TestIngestSameImeiTakeover`, `TestIngestPingKeepsAlive` (`cmd/gps`), `TestPingRenewsIdleDeadline`, `TestImeiTimeoutSeparateFromIdle` (`contracts`).

### H1-07 · Input limits
**Do:** cap on total connections and per IP, and a cap on unknown IMEIs.
**Acceptance**
- 5,000 silent connections from one IP do not stop a good GPS from connecting and receiving its ACK.
- 2,000 invented IMEIs create no more than 100 rows per IP and hour.
- The per-IP cap is configurable: several GPS devices may go out through the same carrier IP.
```bash
cd go && go test -run TestLimits ./cmd/gps
```

**Implemented** (2026-12-28): `gps ingest` caps live connections at 1,000 total and 100 per IP by default; `GPS_MAX_PER_IP` changes the per-IP cap for carrier IPs (a positive integer, startup fails otherwise). Unknown IMEI attempts store IMEI, IP, time and counter only, at most 100 new rows per IP and hour (enforced in `pg.Store.RecordUnknown` with the existing `security.unknown_imei` table, no migration). Test `TestLimits` covers 5,000 silent connections from one IP leaving room for a good GPS and its ACK, the total cap and slot release, the configurable per-IP cap with 150 devices behind one IP, the hourly per-IP row cap, and the unknown-IMEI fields with no telemetry.

### H1-08 · `gps tasks`
**Do:** every day, `security.ensure_partitions` and `security.retire_raw`, with the new role `app_tasks` (DL-38).
**Acceptance**
- With the clock 40 days ahead, ingestion keeps saving.
- `app_tasks` cannot read telemetry, sessions or the log.
- Fewer than 40 days of partitions remain, or a month cannot be retired → visible error in the log.
- Running it twice changes nothing.
```bash
cd go && go test -run TestTasks ./cmd/gps
```

**Implemented** (2026-12-28): migration `0003_tasks.sql` creates the login role `app_tasks` (CONNECT on the project database, USAGE on `security`, EXECUTE on `security.ensure_partitions` and `security.retire_raw` only, both made `security definer` owned by `app_owner`), and grants SELECT on `schema_migration` to the four application roles so every command can run the DL-41 startup check. `gps tasks` runs one pass at startup and every 24 h: alarms with `event kind=tasks_short_partitions` when fewer than 40 days of partitions remain, runs `ensure_partitions`, then `retire_raw` and logs `event kind=tasks_retire_blocked` for every expired month that still has pending or errored packets. Tests: `TestTasks` (real binary and scratch databases: `app_tasks` denied on telemetry, sessions, assets and the log; two runs change nothing; short horizon alarm; blocked and retired months; clock 40 days ahead with ingestion still saving and ACKed), `test_permissions.py` `app_tasks` checks, 5 new breakages (50 total). Schema version 3/3.

### H1-09 · `gps decode`
**Do:** the loop that calls `Store.ProcessNext`.
**Acceptance**
- Killing it midway loses or repeats no records.
- With the database down it waits and continues; it does not burn CPU for nothing.
- It exposes the lag: pending packets and age of the oldest one.
```bash
cd go && go test -run 'TestDecode|TestMultipleDecoders' ./cmd/gps ./pg
```

**Implemented** (2026-12-28): `gps decode` runs as `app_ingest` (existing grants, no migration, no new role) and drains `security.raw_packet` in order through `Store.ProcessNext`; each packet is decoded and saved in one transaction, so a kill midway neither loses nor repeats. It waits 2 s while idle and 5 s after a database error instead of polling in a tight loop, and prints the lag on stdout (`decode_lag pending=N oldest_age_s=N`, measured with the database clock) at startup and on every idle turn. Tests: `TestDecode` (real binary and scratch databases: backlog drained with lag exposed and no repeat on a second run; SIGKILL after 75 of 1,500 records then restart yields exactly 1,500 records and readings; PostgreSQL stopped for 2.5 s keeps CPU ≤ 20 ticks and decoding resumes after restart), existing `pg` `TestMultipleDecoders`, 3 new breakages (53 total).

### H1-10 · Rules and incident tables
**Do:** migration with `rule`, `rule_state`, `incident` and `notice`, all with RLS.
**Acceptance**
- A notice has a unique key: rule + asset + sensor + start + kind.
- Another company: 0 rows on read and 0 on write. The `test_permissions.py` matrix includes them on its own.
- Reading alerts (`alert.read`) is recorded in the log.
```bash
uv run sql/test_permissions.py "host=127.0.0.1 port=5440 user=postgres"
```

**Implemented** (2026-12-28): migration `0004_rules.sql` creates the `rule`, `rule_state`, `incident` and `notice` tables in `public`, all organization-scoped with forced RLS and the `view` policy through `security.visible_orgs(true)`. `notice` has the unique key `(rule_id, asset_id, sensor_id, start, kind)` with `nulls not distinct`. `app_api` reads the four tables, inserts and updates `rule` only as an administrator with a second factor (`security.own_org_admin()`), and acknowledges `notice` with `write` by updating `acked_by` and `acked_at`; it cannot insert `rule_state`, `incident` or `notice`. `app_ingest` reads `rule` and reads, inserts and updates `rule_state`, `incident` and `notice`. Schema version 4/4. Tests: migration fixtures and relation checks, `test_permissions.py` rows for visibility, notice key, rule writes, acknowledgement and ingestion grants (104 OK), 3 new SQL breakages (56 total).

### H1-11 · `gps rules`
**Do:** run `Rule.Step` and `Replay` per sensor and in order, saving their state. `Tick` ("no data") belongs to the pilot.
**Acceptance**
- 30 min out of range: **one** alert. 3 min: **none**. Oscillation at the boundary: one.
- Restarting it at any point duplicates or loses no notices.
- Break during 2 h without network: one "detected later" incident, with its real time.
- A gap without data does not count as time out of range.
```bash
cd go && go test -run TestRules ./cmd/gps && go test -run 'Test.*(Door|Excursion|Oscillation|Gap)' .
```

**Implemented** (2026-12-28): migration `0005_rules_cursor.sql` adds the per-(rule, sensor) cursor column `cursor_xid` to `rule_state` (highest inserting transaction id processed, bounded by the snapshot xmin so a concurrent transaction is never skipped); schema version 5/5 and the later-migration fixtures move to 0006. `gps rules` runs as `app_ingest` (existing grants), reading enabled rules joined to their organization's sensors through `slot`, `sensor_installation` and `asset`, and processing each batch of new readings in device-time order: a batch of prompt live readings goes through `Rule.Step`; a batch containing a reading at or before `last_at` or that arrived more than 5 minutes after its device time goes entirely through `Rule.Replay` and `Rule.Merge` without rewriting the engine. It ignores `Tick` (pilot). Each (rule, sensor) pass is one transaction updating `rule_state` and cursor, inserting or correcting `incident` and inserting `notice` with `on conflict (rule_id, asset_id, sensor_id, start, kind) do nothing`, so a kill or restart midway loses or repeats nothing. Tests: `TestRules` (real binary and scratch databases: 30 min out of range gives one notice; 3 min none; boundary oscillation one; gap without data not outside; 2 h break archive plus current readings in one poll gives one `detected_later` incident with its real start and end; a batch mixing an archived reading with a live one opens no spurious alert; a reading committed after the cursor with an older `received_at` is not skipped; kill and restart across chunks gives one opened and one closed incident), 4 new Go breakages (60 total); core Door/Excursion/Oscillation/Gap tests unchanged.

### H1-12 · Sign in and sign out
**Do:** `gps api` with `POST /api/v1/session` and `DELETE /api/v1/session` (DL-34), and a command to create test users.
**Acceptance**
- Non-existent email and wrong password: same response and similar time.
- 5 failures in 15 min per account slow down attempts; there is also a per-IP limit.
- Cookie `__Host-`, `HttpOnly`, `Secure`, `SameSite=Lax`. A `POST` with another `Origin` is rejected.
- Signing out invalidates the session in the database immediately.
```bash
cd go && go test -run TestSession ./cmd/gps
```

**Implemented** (2026-12-28): migration `0006_session.sql` adds `email` (unique) and `pass_hash` to `security.app_user` and four `security definer` functions (`security.login_account`, `security.open_session`, `security.session_orgs`, `security.close_session`) granted only to `app_api`, so the API still cannot read or write `security.session`, `security.app_user` or `security.membership` directly. Schema version 6/6, later-migration fixtures at 0007. `gps api` serves `POST /api/v1/session` (Argon2id 19 MiB, 2 passes, 1 thread via `golang.org/x/crypto`, Go team; same body and similar time for unknown email and wrong password thanks to a dummy hash) and `DELETE /api/v1/session` (revokes in the database at once); cookie `__Host-session` with `Path=/`, `HttpOnly`, `Secure`, `SameSite=Lax`; `Origin` must equal `GPS_ORIGIN` on `POST` and `DELETE`, `Content-Type: application/json` on `POST`; throttling: 5 failed sign-ins per account in 15 minutes and 20 per IP across accounts (`Retry-After`), in memory with the injected clock. `gps user create --email E --org O --role R [--name N]` reads the password from stdin (minimum 12 characters) and hashes it with Argon2id. Tests: `TestSession` (real binary and scratch databases: sign in, cookie attributes, immediate revocation on sign out, unknown email vs wrong password same body and comparable time, account and per-IP throttling, foreign or missing `Origin` 403, non-JSON 415, weak password refused), `test_permissions.py` sign-in functions and least-privilege checks (115 OK), 4 new Go breakages (64 total). New dependency: `golang.org/x/crypto` v0.62.0 (released 2026-12-15), which also raises its indirect `x/sync`, `x/sys` and `x/text`.

### H1-13 · Live assets
**Do:** `GET /api/v1/assets`, with the shape of [live.example.json](../contracts/ui/live.example.json).
**Acceptance**
- One request = one transaction opened with `security.open_request` or `security.continue_request` (DL-37).
- An `org_id` in the URL, the body or a header is **rejected with 400**. The organization comes from the session; if the user has several, it is chosen at sign-in.
- Without position permission: `position: null` and the reason.
- 100 assets: p95 under 300 ms locally.
```bash
cd go && go test -run TestAssets ./cmd/gps
```

**Implemented** (2026-12-28): migration `0007_session_org.sql` adds nullable `security.session.org_id`, replaces `security.open_session` with a fourth organization argument (single-organization accounts may omit it; multiple organizations must choose at sign-in; unknown membership is rejected with no session row), adds `security.session_org(bytea)` for `app_api`, and lets a shared `asset` view policy expose assets shared through sensor or position permissions. Schema version 7/7; later-migration fixtures move to 0008. `GET /api/v1/assets` returns the exact `live.example.json` shape in one transaction opened with `security.open_request` (or `security.continue_request` for `cursor=`; `next_cursor` round-trips), with the organization always taken from the session. A client `org_id` in the query, JSON body or an `Organization`/`X-Org-Id`/`X-Organization-Id` header is rejected with 400 before any database work; no valid session is 401; without position permission the asset has `position: null`, `position_why: "no_permission"` and never leaks coordinates, while a granted `asset_permission` shows the current position with freshness. Tests: `TestAssets` (401; 400 for org_id in query/body/header with no access-log row; multi-organization choice and single-organization default; exact keys, types, units, UTC times, freshness and cause; position permission through `asset_permission`; cursor round-trip through `continue_request` without a second log row; 100 assets p95 under 300 ms), `test_permissions.py` session organization and shared asset metadata (126 OK), 4 new Go breakages (68 total).

### H1-14 · History and alerts
**Do:** `GET /assets/{id}/readings`, `GET /alerts` and `POST /alerts/{id}/acknowledge`.
**Acceptance**
- 24 h at most per request, with gaps marked.
- Each query leaves a row in the log, with asset and interval (`asset.history` for readings, `alert.read` for alerts).
- "I'm on it" uses `write`, saves who and when, and does not close the alert. A `reader` cannot use it.
```bash
cd go && go test -run 'TestHistory|TestAlerts' ./cmd/gps
```

**Implemented** (2026-12-29): migration `0008_session_user.sql` adds `security.session_user(bytea)` for acknowledgements and `security.alert_org()` with `alert_read` policies on `notice` and `incident`, so an `alert.read` request sees only its organization's alerts and never telemetry, assets or state (DL-42); schema version 8/8, later-migration fixtures at 0009. `GET /api/v1/assets/{id}/readings?from=&to=` opens one transaction with `security.open_request(..., 'asset.history', asset, from, to)`: missing or invalid times and intervals over 24 h are rejected with 400 before the log, gaps longer than two 30 s cadences are marked inside the interval (including both ends), and the `asset.history` log row carries asset and interval; unknown and other-company assets answer the same 404. `GET /api/v1/alerts` opens one transaction with `alert.read` and lists the session organization's notices with incident state. `POST /api/v1/alerts/{id}/acknowledge` requires `Origin` and the `write` action (admin/operator only; reader 403 with no change), saves `acked_by` (session user) and `acked_at` once, keeps the incident open, and answers 404 with the same body for unknown and other-company ids. Client `org_id` variants are rejected 400 before any database work on all three routes. Tests: `TestHistory` and `TestAlerts` (session and interval validation without log rows; gaps marked; log rows with asset and interval; org isolation; same 404; acknowledge saves who and when, does not close, is idempotent, reader 403, foreign origin 403, no session 401), `test_permissions.py` session user, `alert_org` and `alert.read` isolation (126 OK), 4 new Go breakages (72 total).

### H1-15 · HTTP attacks
**Do:** a test that walks **every** registered route with a session from another company.
**Acceptance**
- Someone else's id and a non-existent id give the same response: 404.
- Revoked or expired session, or one from a disabled or removed user: 401 on the next request.
- A new route without a case in the test turns it red.
- 200 concurrent requests from two companies: no mixed response.
```bash
cd go && go test -race -run TestAttacks ./cmd/gps
```

**Implemented** (2026-12-29): the API now builds its mux from one `s.routes()` list exposed as `Server.Routes()`, so `TestAttacks` walks every registered route instead of a hand-written list. `TestAttacks` asserts that the case table `attacksRoutes` matches the routes registered in `contracts/go/api/api.go` (a new route without a case turns the test red, and any route added outside `s.routes()` also fails), that a company-B session gets the same 404 body and status for a company-A id and a nonexistent id on readings and acknowledge (and no mutation), that revoked, expired, disabled-user and removed-membership sessions get 401 on the next request on every authenticated route, and that 200 concurrent requests from two companies return only the caller's own data under `-race`. Tests: `TestAttacks` (three subtests) and `TestAttacksCaseTableMatchesSource`, 3 new Go breakages (75 total).

### H1-16 · Mockup in real browsers
**Do:** open [mockup.html](../contracts/ui/mockup.html) in Arabic in Chrome, Firefox and Safari. **It is the first thing in the interface:** it decides whether `<bdi>` or Unicode controls are used.
**Acceptance**
- "2–8 °C", "-18.4 °C", times and plates read well in all three. A screenshot of each in `evidencias/`.
- The result is written in [DECISIONS.md](DECISIONS.md).
```bash
xdg-open ui/mockup.html      # visual check; in Safari a Mac or an iPhone is needed
```

**Implemented** (2026-12-28): captured the Arabic mockup in default `<bdi>` mode (no `ctl=1`) for 6 views (`map`, `detail2`, `detail7`, `detailb`, `alerts`, `offline`) at 1280×720 in Google Chrome 159.0.8154.112 and in Gecko via Zen 1.28b (Firefox-based), stored in `evidencias/2026-12-28/h1-16/` with `captures.log`. `2–8 °C`, `-18.4 °C` (Arabic locale `-18,4 °C`), 24-hour times and plates render correctly with `<bdi>` in both. Result recorded in `docs/DECISIONS.md` DL-50. Not tested: stock Firefox and Safari (not available on this Linux host; Safari needs a Mac or an iPhone, and WebKitGTK/Epiphany automation crashes); both stay in `docs/QUESTIONS.md` for a check before the pilot.

### H1-17 · React: sign in and list
**Do:** `contracts/web`, with the exact versions from [supply/lock](../contracts/supply/lock/package.json). `gps api` serves the files.
**Acceptance**
- The list shows name, plate, temperature and freshness, without waiting for the map.
- An expired datum shows "—" and the time of the last valid one, also without network.
- FR, AR and EN with `messages.json`; `lang` and `dir` change together.
- Initial code of 150 KB compressed at most. CSP without `unsafe-inline`.
- `test.sh` includes the new package.
```bash
cd web && pnpm install --frozen-lockfile && pnpm run build && pnpm test
```

**Implemented** (2026-12-29): `contracts/web` is a React 19.3.1 + Vite 8.4.4 + TypeScript 7.0.2 single-page app with the exact dependency versions and lockfile from `contracts/supply/lock` (`pnpm-workspace.yaml` and `.npmrc` mirror `contracts/ui`; no new dependency, no test framework). It signs in with `POST /api/v1/session` (`credentials: 'same-origin'`, JSON body, API error message shown for 401/403/429/415, password cleared on success), polls `GET /api/v1/assets` every `poll_after_s` (default 15 s) while the tab is visible and pauses when hidden, and renders the list without a map: asset name, plate, temperature(s) in the server unit and freshness `up_to_date`/`delayed`/`no_data`/`never` from `fresh_until`/`lost_at` against `server_now` plus a monotonic clock (never the phone clock). Expired sensors show `—` and the last valid value/time; the last response keeps ageing offline. FR/AR/EN texts come from `contracts/ui/messages.json` (existing `fresh.*` and `ui.last_valid` reused; new sign-in/list keys in all three languages); `lang` and `dir` change together; figures/times/plates use `<bdi dir="ltr">`, names `<bdi>`, no Unicode bidi controls reach the DOM, CSS is logical only and buttons are at least 40 px high. `gps api` serves `contracts/web/dist` from a runtime directory found from the working directory or executable (`web/dist` or `contracts/web/dist`, no new required environment variable): `/` and unknown non-API GET paths serve `index.html` with `Content-Type: text/html; charset=utf-8` and CSP `default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'` (no `unsafe-inline`/`unsafe-eval`), hashed `/assets/*` use immutable caching and correct content types, missing assets are 404, `/api/v1/*` is untouched; clean checkout `go build ./...`/`go test ./...` works without pnpm (the web test skips when dist is absent). Tests: 21 `node --test` checks (freshness thresholds and offline ageing, expired `—` plus last-valid time, FR/AR/EN lookup and language/direction pairing, no bidi controls, sign-in payload/errors, built HTML without inline script/style/`style=`, 150 KB gzip -9 budget; actual bundle about 75 KB compressed), `TestWeb` against the real binary (CSP, HTML, SPA fallback, immutable hashed assets, missing asset 404, `/api/v1/*` untouched), 3 new Go breakages (78 total). `contracts/test.sh` builds and tests `contracts/web` before the Go tests and adds `web` to `supply/verify.py`; `mise run quick` stays free of pnpm.

### H1-18 · Card and alert
**Do:** asset card with its sensors one by one, 24 h history and "I'm on it".
**Acceptance:** two taps from the alert to "I'm on it". Operated with the keyboard only. Gaps are shown as gaps.
```bash
cd web && pnpm test && pnpm run e2e
```

**Implemented** (2026-12-30): `contracts/web` now has the asset card, the 24 h history and the alert acknowledge flow on top of H1-17, with no new dependency and no router install (the pinned TanStack packages stay unused). The list opens a card per asset (`#/asset/<id>` kept in the URL hash) listing sensors one by one with value, freshness, last valid and a history strip from `GET /api/v1/assets/{id}/readings?from=` (server_now minus 24 h) `&to=` (server_now): the `gaps` returned by the API are drawn as explicit gap segments (`class="gap"` with an accessible label, never a line across the gap and no interpolated reading). An Alerts tab lists open notices from `GET /api/v1/alerts` (asset, kind, start); activating an alert opens that asset card with the alert highlighted and its "I'm on it" button (`ui.acknowledge`, `POST /api/v1/alerts/{id}/acknowledge` with the same-origin cookie, no body), which shows the acknowledged time without reloading and refreshes the alert list. Every control is a native button or link reachable with Tab and activated with Enter or Space, with a visible focus outline; the whole flow alert → card → "I'm on it" takes two activations. New FR/AR/EN keys in `contracts/ui/messages.json` (776 of 776 text checks), figures/names isolated with `<bdi>` as in H1-17, bundle 78 KB gzip. Tests: 38 `node --test` checks (17 new: history model with gaps preserved and no interpolation, alert list and acknowledge payload/errors, card markup sensors one by one and gaps as gaps, ack button label, keyboard-reachable markup, new i18n keys), plus `pnpm run e2e` (`contracts/web/e2e.mjs`): one disposable PostgreSQL database from `PG_DSN`, the real `gps api` binary, and headless Google Chrome 159 driven over the DevTools Protocol with Node's built-in WebSocket — keyboard only from sign-in to the alerts tab, alert row (Enter), card with gaps rendered, "I'm on it" (Space) and database acknowledgement, no extra package. `pnpm run e2e` skips cleanly when `PG_DSN` or Chrome is missing and is documented in `docs/TESTING.md` (CI keeps running `pnpm test`); no Go change (breakages stay 78).

### H1-19 · Map
**Do:** MapLibre with a PMTiles file of Algeria served by `gps api`.
**Acceptance**
- No request goes out to another domain.
- Arabic labels legible and properly joined.
- Refreshing does not move the map or the selection. If the map fails, the list continues.
- OpenStreetMap attribution visible.
```bash
cd web && pnpm run e2e -- map
```

**Implemented** (2026-12-30): a new Map tab loads MapLibre GL 6.22 with the `pmtiles` protocol over a local Algeria extract served by `gps api` at `GET`/`HEAD /map/algeria.pmtiles` (Range support through `http.ServeContent`, found by `mapDataFile` walking up for `map/algeria.pmtiles`, optional `GPS_MAP_FILE` for tests, 404 for any other `/map/*` path, never the SPA index). The map file is git-ignored data (`map/README.md` records the Protomaps build, bbox, zoom range and sha256); without it the map shows a localized error (`ui.map_error`) and the asset list on the same view keeps working. The style is built in code with no external host: no glyphs server (MapLibre's local TinySDF fallback with a local Arabic-capable font stack), no sprites, labels preferring `name:ar` then `name:fr` then `name`, and the OpenStreetMap attribution visible. MapLibre and its worker are emitted as separate hashed same-origin assets and loaded lazily when the tab opens, so the initial bundle stays 78 KB gzip (budget 150 KB); CSP gains only `worker-src 'self' blob:` and `img-src ... blob:` and keeps no `unsafe-inline`/`unsafe-eval`. View, camera and selected asset live in the URL hash (`#/map&map=lon,lat,zoom&asset=<id>`), so a reload restores the same camera and selection; legacy `#/asset/<id>` links still work. Keyboard control (arrows, +/-) moves the camera. Tests: `contracts/web/map_test.mjs` (6 checks) and `TestWeb` map subtests (Range 206, 404 for other map paths and for a missing file, CSP additions); one new Go breakage (map path falling back to the SPA), 79 of 79 detected. Evidence: `evidencias/2026-12-30/h1-19/chrome_map_ar.png` shows Arabic place labels joined and legible. `pnpm run e2e -- map` (`contracts/web/e2e_map.mjs`, sharing the CDP/DB harness in `e2e_harness.mjs`) runs against the real `gps api`, PostgreSQL and the real map file: only same-origin requests, Arabic labels rendered, attribution visible, reload keeping camera and selection, and a blocked map file leaving the list usable; it skips cleanly without `PG_DSN`, Chrome or the map file.

### H1-20 · The whole chain
**Do:** `demo.sh` starts the database, processes and simulator, and checks the four points of ["Done when"](PRD.md#done-when).
**Acceptance:** exits with 0 on a fresh clone. Repeated three times in a row without failures. The times of each stage are left in `evidencias/`. Closing this task triggers annotated tag `v0.1.0` on `main`, marked not sellable (DL-41).
```bash
for i in 1 2 3; do ./demo.sh || break; done; echo "exit $?"
```

**Implemented** (2026-12-30): `contracts/demo.sh` builds `gps` and `simulator`, creates a disposable PostgreSQL with a fresh schema, seeds 2 companies, 10 devices, sensors, installations and a cold-chain rule, starts `ingest`, `decode`, `rules`, `tasks` and `api`, and runs `simulator` (new `-start` and `-first` flags select device time and fleet position) to prove the four points of `docs/PRD.md#done-when`: (1) 300 acknowledged records saved after stopping the database and after killing reception; (2) 241 readings (1 current + 240 of 2 h) after an offline backfill, with `reading_state` at the newest reading; (3) a 30 min cold break produces one alert (late replay: `detected_later`), a 3 min door open none; (4) company B gets the same 404 as a nonexistent id for company A readings and acknowledge, and sees only its own assets. Each run writes its stage times to `evidencias/YYYY-MM-DD/h1-20-demo-<time>.log`; the three runs closing this task are in `evidencias/2026-12-30/`. Tag `v0.1.0`, annotated and not sellable (DL-41).

---

## Follow-ups from the H1-04 review

Non-blocking advisory findings from native review `review-d2910b43c58917b2` (approved and burned; recorded in [odd/tasks/h1-04-db-closure.md](../odd/tasks/h1-04-db-closure.md) L9). None reopens H1-04; each is separate later work. Claims are the reviewers' own text.

- **R3-001** (reliability, `contracts/go/pg/store.go` lines 86-89, WARNING): "Missing-partition detection depends on the English substring in the server-supplied PostgreSQL error message. PostgreSQL localizes error messages according to the server locale, so on a non-English server the same SQLSTATE 23514 can be translated; missingPartition then returns false, permanent treats the error as permanent, and ProcessNext sets the packet aside instead of leaving it pending for retry. This fails the requested missing-partition behavior in otherwise valid deployments."
- **R3-002** (reliability, `contracts/sql/migrations/0002_db_closure.sql` lines 10-14, WARNING): "Revoking CONNECT from PUBLIC on postgres and template1 affects every non-superuser role in the cluster, while only the four named roles are regranted on the current database. A valid pre-existing maintenance or monitoring role loses access to postgres, and a non-superuser with CREATEDB can lose template1 access needed to create databases. The requested restriction only concerns the application roles, so this is an overbroad availability regression."
- **R4-001** (resilience, `contracts/go/pg/store.go` line 49, WARNING): "The new retry_at predicate leaves future-retry packets pending while selection still orders only by id, and the migration adds no index containing retry_at. With N packets deferred by one missing partition, each poll for a newer due packet must walk past the deferred prefix; a backlog therefore turns normal queue polling into repeated O(N) scans and can add latency to valid packets precisely during the missing-partition failure this change is meant to survive."
- **R4-002** (resilience, `contracts/go/pg/store.go` lines 61-68, WARNING): "Missing-partition packets are rescheduled forever at a fixed 30-second interval with no backoff or terminal state. If the partition is never recreated, such as for a dropped or out-of-retention old month, every affected packet becomes due again every 30 seconds indefinitely; a backlog of N packets causes N repeatedly failing transactions per 30-second cycle and repeatedly delays newer valid packets instead of bounding or escalating the failure."
- **R4-003** (resilience, `contracts/go/pg/store.go` lines 64-68, WARNING): "The transaction rollback releases the row lock before retry_at is persisted by a separate pool update, and that update has no decoded_at-is-null guard. A concurrent ProcessNext consumer using the same FOR UPDATE SKIP LOCKED selection can take the packet in that window; if it succeeds after the partition appears, the delayed update still writes error and retry_at onto the already decoded row, making a recovered packet look indistinguishable from a permanently rejected one and causing duplicate processing attempts if the partition remains absent."

---

## After Milestone 1, summarised

**Pilot** (needs the real GPS)
1. The nine [hardware tests](QUESTIONS.md#3-what-still-needs-testing). **This first:** they can change the design.
2. Codec 8; humidity, battery, door and movement of the EYE.
3. Sensor registration with a real reading and correction of wrong links.
4. Inherited position for trailers without a GPS.
5. Email with retries and grouping. "No data" rule.
6. Second factor and sessions screen.
7. Customer registration with verified identity.
8. Second server, daily backup, rehearsed restore and external monitoring.

**Sellable**
Trips, geofences (evaluated outside SQL), PDF and Excel reports, export for ARPCE, pharmacy profile and calibrations.
