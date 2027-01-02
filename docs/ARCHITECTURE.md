# Architecture

24 December 2026 · Decisions: [DECISIONS.md](DECISIONS.md) · What is built and in what order: [PRD.md](PRD.md) and [BACKLOG.md](BACKLOG.md) · Test results: [VERIFICATION.md](VERIFICATION.md)

**The idea in one sentence:** what lasts is the raw data and the contracts; everything else changes piece by piece without touching the core.

**[P]** = tested on 24-12-2026 with a simulated GPS. **[D]** = decided, not tested. **[H]** = needs the real GPS.

1. [What exists and what does not](#1-what-exists-and-what-does-not) · 2. [The path of a datum](#2-the-path-of-a-datum) · 3. [The pieces](#3-the-pieces) · 4. [How far a single process goes](#4-how-far-a-single-process-goes) · 5. [What happens when something fails](#5-what-happens-when-something-fails) · 6. [Permissions, session and log](#6-permissions-session-and-log) · 7. [How long each datum lives](#7-how-long-each-datum-lives) · 8. [Interface contracts](#8-interface-contracts) · 9. [FR, AR, EN and times](#9-fr-ar-en-and-times) · 10. [Dependencies and publication](#10-dependencies-and-publication) · 11. [From 2026 to 2050](#11-from-2026-to-2050)

---

## 1. What exists and what does not

| Exists and is tested | Does not exist yet |
|---|---|
| TCP reception with ACK only after saving | History and alert routes, HTTP attack checks |
| Codec 8 Extended decoder | **Codec 8 decoder** (saved and acknowledged, not interpreted) |
| Raw, history and current state in PostgreSQL; `gps rules` runs `Rule.Step` and `Replay` per sensor and saves state, incidents and notices (H1-11) | Real delivery of notices |
| Rules engine, as pure functions | — |
| Row-level permissions, session, live assets API and access log | React interface (there is an HTML mockup) |
| Texts in FR, AR and EN | Real map, backups, second server, monitoring |

**The GPS is simulated.** The code is contracts with tests, not a product: [contracts/](../contracts/README.md). One command repeats everything in about 2 minutes.

**There is no executable program** (`main`). Today there are only packages, schema and tests. The product grows inside `contracts/go`, in `cmd/` subfolders (DL-32).

---

## 2. The path of a datum

```
GPS ──TCP──▶ Ingestion ──▶ raw packet ──▶ ACK to the GPS
                                  │ (later, unhurried)
                                  ▼
                            Decoder ──▶ single record (no duplicates)
                                                  │
                        ┌─────────────────────────┼──────────────────┐
                        ▼                         ▼                  ▼
                    history                current state       rules engine ──▶ notice
                        └────────────┬────────────┘
                                     ▼
                     row-level permissions + access log
                                     ▼
                               API ──▶ FR/AR/EN interface
```

**Three rules that are not negotiable**
1. **The ACK leaves only after saving to disk.** The decoder never blocks it.
2. **The raw data is not modified.** If a decoder had a bug, it is fixed and the data is run through again.
3. **The core uses only the Go standard library.** A test fails if anyone imports anything else.

**Three principles in the face of failure:** "I don't know" never becomes "fine". Nothing is discarded silently. One of our failures is not presented as the customer's failure.

---

## 3. The pieces

Each piece fulfils a contract ([ports.go](../contracts/go/ports.go), [0001_schema.sql](../contracts/sql/migrations/0001_schema.sql)) and can be changed without touching the others. *Latent* = the contract allows it, but it is not built.

| Piece · contract | Milestone 1 and pilot | Latent | What justifies changing or scaling it |
|---|---|---|---|
| **Ingestion** · `RawStore`, `DeviceRegistry` | One Go process, TCP. Codec 8 and 8E are saved and acknowledged | UDP, MQTT, TLS, several nodes | ACK p99 > 2 s for 10 min, or a customer with devices that do not speak TCP |
| **Decoder** · `Decoder` | Teltonika 8E; Codec 8, in the pilot | Other manufacturers, Codec 12/13/14/16 | First contract with another GPS. Add processes if catching up after a 2 h outage takes more than 15 min |
| **Raw data** · `security.raw_packet` | PostgreSQL, 90 days, monthly partition | Cheap file archive | Raw > 40 % of the disk |
| **History** · `TelemetryStore` | PostgreSQL with monthly partitions | Hourly summaries, ClickHouse | > 500 GB in use, or p95 of "24 h of one sensor" > 500 ms |
| **Current state** · `reading_state`, `position_state` | One row per sensor and per asset | In-memory cache | Map p95 > 300 ms with reviewed indexes |
| **Rules** · `Rule.Step`, `Tick`, `Replay` | `gps rules` runs Step and Replay per sensor and saves state, incidents and notices (H1-11); "no data", in the pilot. Tables `rule`, `rule_state`, `incident` and `notice` with RLS (H1-10) | Door, geofences, combined | p95 delay > 30 s. **Split by sensor; do not rewrite** |
| **Notices** · `Notifier` | Notice in the app; email, in the pilot. Queue in PostgreSQL | SMS, WhatsApp, signed webhook | > 1 % undelivered in 10 min |
| **Queue** · table with `SKIP LOCKED` | The same database | NATS JetStream | More than one ingestion node |
| **Permissions** · `AssetReader`, RLS | Platform → customer, and between companies | Distributor and subdistributor, **written and switched off** | First signed distributor |
| **Log** · `security.access_log` | Every history query; live map every 5 min | Signed external copy | A customer or regulator requirement |
| **Map** · `MapSource` | MapLibre and PMTiles on our own server | Routes, traffic, satellite | A customer pays for exact addresses or traffic |
| **Interface** · [`live` JSON](../contracts/ui/live.example.json) | React + TanStack, adapted to mobile | Native app | > 30 % of daily users miss notices because they have no app |
| **Languages** · [messages.json](../contracts/ui/messages.json) | FR, AR, EN | Others | A new country |

The thresholds are my proposals, not measurements of customers. They are adjusted in the pilot.

**Not built now:** microservices, Kafka, Kubernetes, ClickHouse, native app, multi-region, AI or white label. They add daily operation without solving a problem of the first customer.

---

## 4. How far a single process goes

Measured on 24-12-2026 on 2 CPU, 2 GB and local disk, PostgreSQL 18.7, with one sensor per frame [P]. Three passes.

| Measure | Result |
|---|---|
| Saving raw | 28,994–31,687 records/s |
| Decoding, one process | 1,694–1,836 records/s |
| With two | 3,105–3,365 records/s |
| With four | 3,623–3,819 records/s: the 2 CPUs are full |

The limit is **recovering from an outage**, not day to day. Calculation with one record every 30 s, 2 h outage, 1,700/s with one decoder and 3,200/s with two:

| Devices | Normal load | Catch-up with one | With two |
|---:|---:|---:|---:|
| 1,000 | 33/s | 2.4 min | 1.3 min |
| 5,600 | 187/s | **15 min: add the second one** | 7.4 min |
| 10,600 | 353/s | 31 min | **15 min: more CPU or batched writes** |

- With several decoders the result is identical: nothing lost or repeated [P].
- **Not measured:** frames with four sensors, which will be slower.
- **Long transactions:** they can bloat the queue table ([Brandur](https://brandur.org/postgres-queues)). With one open for 25 s I measured 925 and 1,624/s, against 1,468 and 1,551/s without it: **not conclusive** at this scale. Rule: no transaction longer than 30 s against the primary database.

---

## 5. What happens when something fails

### Data offline or out of order

| Situation | Rule | Status |
|---|---|---|
| 2 h of data arrive together | Saved with their measurement time and arrival time | [P] |
| An old datum arrives after a newer one | Enters history. **Does not change current state** | [P] |
| During those 2 h there was a cold break | "Detected later" incident, with real start and end. A single notice | [P] |
| Gap without measurements | Does not count as time inside or outside range | [P] |
| Repeated record | Recognised by device, time and fingerprint. Acknowledged and not duplicated | [P] |
| Time ahead by more than 5 min, or from more than 180 days ago | Quarantine: no state, no visible history, no alerts | [P] |

The 180-day cap comes from the declared memory of an FMC130: about 146 days at one record every 30 s.

### Bluetooth sensors

| Situation | Rule | Status |
|---|---|---|
| Two GPS devices hear the same sensor | Two readings with their source GPS and **a single state**, the most recent | [P] |
| The sensor is moved from one slot | Each reading goes to the sensor linked **at that time** | [P] |
| Two sensors in the same slot at once | The database rejects it | [P] |
| Sensor installed and not registered | Recorded in `security.unlinked_slot`. On registering it **it is recovered from the raw data, if 90 days have not passed** | [P] |
| Sensor error (25000/25001) | The last valid reading is kept **with its time**; the "no data" clock starts | [P] |
| The GPS slot does not match the registered one | The real configuration is read at installation and every month | [H] |

**Limit:** in MAC mode the frame carries the slot (1 to 4), not the MAC. If someone reconfigures the GPS by hand, the data does not reveal it. That is why the `verified_at` column exists.

### GPS, network and server

| Situation | Rule | Status |
|---|---|---|
| The GPS sends a `0xFF` byte between frames (*Network ping*) | Ignored, up to 64 in a row. It used to break the next frame and lose the connection | [P] |
| The month's partition does not exist | No ACK and no save. It recovers once created | [P] |
| IMEI not registered | Replies `0x00`, records the attempt and stores no telemetry | [P] |
| Database down | **Silence.** "I don't know" is not "I don't recognise you" | [P] |
| The database rejects the write | No ACK; the GPS keeps the datum | [P] |
| Sudden cut with 60 devices | 2,400 acknowledged = 2,400 saved | [P] |
| Corrupt frame | No ACK. On the third in a row, close | [P] the ACK |
| Unknown format with a valid CRC | Saved and acknowledged, to decode it later | [P] |
| Our 40 min outage with 1,000 devices | **0** disconnection notices; without this rule, 1,000 false ones | [P] |
| The GPS resends if it gets no ACK, with the same bytes | **It is an assumption (S-06). Everything above depends on it** | [H] |

### Two servers from the first customer [D]

The ACK erases the datum from the GPS. If the only disk breaks afterwards, that datum exists nowhere.

- Continuous and **asynchronous** copy to the second server, both in Algeria. A second server that is down does not stop ACKs.
- **Price:** if the first is lost entirely, the last few seconds already acknowledged are missing. Alarm if the delay exceeds 60 s.
- The second does not take over by itself: a person decides. Two active servers at once is worse than a few minutes of downtime, because the GPS keeps storing in the meantime.
- The replica **does not replace the backup**: an accidental deletion is replicated too. Separate daily backup, and a restore rehearsed every month.

**The IMEI is not a password.** It is printed on the label, and merely knowing it allows storing a false position [P]. **Limits (H1-07):** 1,000 live connections total, 100 per IP by default (`GPS_MAX_PER_IP` raises the per-IP cap for carrier IPs), and at most 100 new unknown-IMEI rows per IP and hour. The strong solution is TLS or a private carrier network [H].

---

## 6. Permissions, session and log

Everything is enforced by the database, so a bug in the API cannot bypass it. **126 of 126 tests** ([test](../contracts/sql/test_permissions.py)).

| Rule | Detail |
|---|---|
| Without declaring who, what and why | **0 rows** |
| Hierarchy | Platform → distributor → subdistributor → customer. In v1 only platform and customer act; the switch is off and toggling it migrates no data |
| Seeing downwards | Does not allow writing downwards |
| Between companies | Permission per asset and per data kind. The trailer owner sees temperature; position, only if the truck owner grants it |
| **Session** | 30 days **without use** per device; using it renews it. Revoking it also cuts what is already open |
| **Second factor** | Only for administration (including granting permissions) and export. Valid for 12 h |
| Log | One row per history query; live map, one every 5 min. Nobody modifies it, not even the owner of the tables |
| Support | Requires writing a reason |
| Removing someone from the organization, or disabling them | Also cuts what they already had open |
| Granting and revoking | Granting requires administration and a second factor. **A revocation cannot be undone**: it has to be granted again |
| Partitions and new functions | Born closed: RLS with no policies on every partition, and no function can be executed without explicit permission |

Reading 1,000 readings goes from 1.5–1.8 ms to 2.5–3.6 ms (p50, three measurements). The log takes between 659 and 847 bytes per row: with the map open 8 h a day, about 63–81 KB per user.

**Known limits**
- A PostgreSQL superuser can alter the log. Nobody should use that account day to day.
- The action is free text: `security.open_request` accepts an invented one (H1-04).
- A cross-company permission also shows data from before its start date. Pending decision: [QUESTIONS.md](QUESTIONS.md).

---

## 7. How long each datum lives

| Datum | Initial term | Note |
|---|---|---|
| **Raw data** | 90 days | Deleted by complete months: in practice, between 90 and 121. **A month with undecoded or errored packets is not deleted automatically** and raises a notice [P] |
| Deduplication key | 7 months | Longer than the raw data, on purpose: a GPS can resend data from 146 days ago |
| Positions | 12 months | Per organization |
| Temperature | 12 months; **5 years in pharmacy** | Interpretation of the regulation, to be confirmed |
| Access log | 1 year minimum | Required by the tender specification |

**A consequence worth keeping in mind:** after 90 days it is no longer possible to correct badly decoded data or recover an unregistered sensor. That is why both must warn in days, not months.

**Daily task, essential:** `security.ensure_partitions(today)` creates the current month's partitions and the next 2. **Without a partition nothing is saved, and without saving there is no ACK**: ingestion stops entirely. The previous schema had them written up to December 2026 and would have stopped on 1-1-2027 ([test](VERIFICATION.md)). `gps tasks` (H1-08) runs it every day together with `security.retire_raw`, as `app_tasks` (DL-38); it logs an error when fewer than 40 days of partitions remain or a month cannot be retired.

**Decoding (H1-09):** `gps decode` drains pending packets in order through `Store.ProcessNext` as `app_ingest`. Each packet is decoded and saved in one transaction, so killing the process midway neither loses nor repeats records. While the queue is empty it waits 2 s, and 5 s after a database error, so it does not poll in a tight loop. It exposes the lag on stdout (`decode_lag pending=N oldest_age_s=N`, database clock) at startup and on every idle turn.

**Route inventory (H1-15):** `Server.routes()` is the single list of registered routes; `Handler()` serves it and `Routes()` exposes it so `TestAttacks` covers every route and a new one without a case fails.

**History and alerts (H1-14):** `GET /api/v1/assets/{id}/readings?from=&to=` accepts at most 24 h, logs `asset.history` with the asset and interval, and marks gaps longer than two 30 s cadences (including interval edges). `GET /api/v1/alerts` logs `alert.read`, which by DL-42 sees notices and incidents of its organization but no telemetry, assets or state. `POST /api/v1/alerts/{id}/acknowledge` logs `write` (admin/operator only), stores `acked_by` from `security.session_user` and `acked_at`, and never closes the incident.

**Interface and sessions (H1-12):** `gps api` serves `POST /api/v1/session`, `DELETE /api/v1/session` and `GET /api/v1/session` on `GPS_HTTP_ADDR`. The GET probe answers `204` with `Cache-Control: no-store` when the presented cookie names a live session and its organization (`security.session_org`) and `401` otherwise, so a page reload keeps the signed-in interface without reading customer data. Passwords are Argon2id (19 MiB, 2 passes, 1 thread); sign-in and sign-out go through `security definer` functions granted to `app_api` (`login_account`, `open_session`, `session_orgs`, `close_session`). The cookie is `__Host-session` (`Path=/`, `HttpOnly`, `Secure`, `SameSite=Lax`) and the database holds only its SHA-256. Unsafe requests must come from `GPS_ORIGIN`. Failed sign-ins are throttled: 5 in 15 minutes per account and 20 per IP. `gps user create` makes test accounts with the password read from stdin.

**Live assets (H1-13):** `gps api` also serves `GET /api/v1/assets` with the shape of [live.example.json](../contracts/ui/live.example.json). Each request is one transaction opened with `security.open_request(token, session_org, 'asset.live')`, or `security.continue_request` when `cursor=` carries a previous `next_cursor`; every query runs inside it with `app.request` set. Migration `0007_session_org.sql` adds the nullable `security.session.org_id` chosen at sign-in (single-organization accounts may omit the choice; multiple organizations must choose it), the `security.session_org` function, and a shared view policy on `asset` for sensor or position grants. A client `org_id` in the query, body or header is rejected with 400 before the database; without a position permission the asset has `position: null` and `position_why: "no_permission"`. Freshness uses the default 30 s cadence (`contracts.NewFreshness`); sensor values come from `reading_state`, positions from `position_state` with coordinates converted from 1e7 degrees; 100 assets answer under 300 ms at p95 in `TestAssets`.

**Web app (H1-17):** `contracts/web` is a React 19.3.1 + Vite 8.4.4 + TypeScript 7.0.2 single-page app using the exact versions pinned in `contracts/supply/lock/package.json` (TanStack Query, Router, Table, MapLibre and PMTiles are pinned for H1-18/H1-19; the map is not loaded in H1-17). `gps api` serves the built `contracts/web/dist` for `/` and unknown non-API GET paths with `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'` (no `unsafe-inline`, no `unsafe-eval`), hashed `/assets/*` with immutable caching and a missing asset as 404; `/api/v1/*` routes are untouched and no new required environment variable exists. The static directory is found at runtime from the working directory or executable (`web/dist` or `contracts/web/dist`), so `go build ./...` and `go test ./...` work on a clean checkout without pnpm; `TestWeb` skips when the build is absent. The app signs in with `POST /api/v1/session` (`credentials: 'same-origin'`), probes `GET /api/v1/session` on mount to stay signed in across a reload (a `401` shows the sign-in form), polls `GET /api/v1/assets` every `poll_after_s` (default 15 s) while the tab is visible and pauses when hidden. Freshness (`up_to_date`, `delayed`, `no_data`, `never`) is computed from `freshness.fresh_until` and `lost_at` against `server_now` plus a monotonic clock, never the phone clock, and keeps advancing offline from the last fetched response; expired sensors show `—` and the last valid value/time. `lang` and `dir` change together, figures/plates/times use `<bdi dir="ltr">`, names use `<bdi>`, the DOM contains no Unicode bidi controls, CSS uses logical properties and buttons are at least 40 px high. **Card and alerts (H1-18):** the list opens an asset card (`#/asset/<id>`) with sensors one by one, last valid and a 24 h history strip from `GET /api/v1/assets/{id}/readings` where the API's `gaps` render as explicit gap segments (never interpolated); an Alerts tab lists open notices from `GET /api/v1/alerts` and activating one opens the card with that alert highlighted, so "I'm on it" (`POST /api/v1/alerts/{id}/acknowledge`) is the second activation and works with Tab plus Enter/Space only. `pnpm run e2e` drives headless Chrome over the DevTools Protocol against the real `gps api` binary and a scratch database (no extra dependency; skips without `PG_DSN` or Chrome).

---

## 8. Interface contracts

Mockup without a server: [mockup.html](../contracts/ui/mockup.html). The data is made up and the map is a drawing.

### Flows before screens

| User question | Path | Done when |
|---|---|---|
| Where is it and how warm is it? | Open → list | 0 taps to see the temperature; 1 for the detail |
| I have been notified, what do I do? | Notice → card → "I'm on it" or "Silence for 1 h" | 2 taps from the notice |
| Data is not arriving, whose fault is it? | Disconnections | The cause can be read without calling support |
| Can I prove what happened? | Card → period → download *(no mockup)* | The report also shows the gaps |
| I installed a sensor, does it work? | Asset → add sensor *(no mockup)* | The registration does not close without a real reading |

### Freshness per sensor

Each datum arrives with `observed_at`, `received_at`, `fresh_until` and `lost_at`. **The server sets the thresholds; the screen only compares times.**

| State | When | What is shown |
|---|---|---|
| **Up to date** | Up to 2 times the cadence (60 s if it measures every 30 s) | Value, `●` |
| **Delayed** | Up to 5 min or 3 cadences, whichever is greater | Value and time, `◐` |
| **No data** | From then on | **"—" instead of the value**; below, the last valid one with its time, `○` |
| **Never received** | No reading at all | "—", no invented time |

- Each sensor has its own. There is no "last connection" that covers them all.
- The datum ages even when the phone has no network: server time plus the internal clock, never the phone's time.
- The time is the GPS's, because the EYE does not send its own. The card says so.
- The state never depends on colour alone.

### Map and card

- **The list appears first and works without a map.**
- Refreshing does not move the map, zoom or selection. If a filter hides assets, it reads "42 of 50".
- Without position permission there is no marker, and the card says who does not share it. Temperature remains visible.
- A marker group takes **the worst state** it contains *(no mockup)*.
- Card order: name and plate → GPS status → open alert → sensors, one by one.

### Alerts without excess

| Rule | Accepted value | Test |
|---|---|---|
| Time outside before notifying | **10 min** | Door open 3 min: 0 notices |
| Time inside before closing | **10 min** | 3 h excursion: 360 readings outside, **2 notices** |
| Margin to return | **0.5 °C** | 4 h oscillation: 16 notices without margin, **1 with it** |
| Common cause | Grouped | 126 signals, **2 messages** |
| Silence | 1 h | Holds delivery; **detection continues** |

Three groups: **open now**, **detected later** and **closed**. "I'm on it" saves who and when, but does not close the alert: only temperature closes it.

### Disconnections: a single cause

It is searched in this order and the first one that holds is shown.

| Cause | Text | Who is notified |
|---|---|---|
| 1. Our platform | "The problem is on our side since 11:21" | Us. **Never customers** |
| 2. The phone has no network | "You are offline. Data from 11:30" | Nobody |
| 3. The GPS does not respond | "GPS silent since 09:12. So are its sensors" | One notice per GPS, not one per sensor |
| 4. Sensor error | "Sensor error. Last valid value…" | Customer, if it exceeds the time without data |
| 5. Sensor not heard | "Sensor not heard. The GPS is responding" | Same |
| 6. Wrong GPS clock | "Data set aside" | Us |

### Budget for poor coverage

| Measure | Proposed limit |
|---|---|
| List visible at 1 Mbit/s | 3 s |
| Initial code, no map | 150 KB compressed |
| Map, loaded separately | 465 KB (MapLibre 6.22.0): about 3.7 s at 1 Mbit/s |
| Live update | Every 15 s and only changes. With the tab hidden, it stops |
| Buttons | 40 px high minimum |

---

## 9. FR, AR, EN and times

Without isolation, **7 of 8 test texts get out of order** in Arabic: "2–8 °C" reads "C° 8–2". With isolation, none [P].

| # | Rule | How it is checked |
|---:|---|---|
| 1 | `lang` and `dir` go in `<html>` and change together | 36 screenshots |
| 2 | **Every variable is isolated:** `<bdi dir="ltr">` for figures, times, ranges and plates; `<bdi>` for names | Fails if a figure is left outside |
| 3 | In email, SMS and notifications: U+2066 or U+2068, and U+2069 on closing | [verify_texts.mjs](../contracts/ui/verify_texts.mjs) |
| 4 | Nobody types those controls by hand in a translation | Same |
| 5 | Only logical CSS properties (`inline-start`), except map position | Automatic review |
| 6 | **The map is not mirrored.** The "back" arrow is | Screenshot |
| 7 | **Complete sentences, never glued fragments.** Arabic has six plurals | A missing plural = failure |
| 8 | Forced 0–9 figures (`numberingSystem: 'latn'`). `ar-MR` and `ar-EG` give others by default | Same |
| 9 | Forced 24 h time (`hourCycle: 'h23'`). `fr-DZ` and `fr-TN` give 12 h by default | Same |
| 10 | Negative ranges with dots: "-25…-15 °C" | Screenshot |
| 11 | **The server sets the time offset** (`time_zone` in the JSON), not the phone | Same |
| 12 | Map labels: `name:ar`, then `name:fr`, then `name`. [MapLibre](https://github.com/maplibre/maplibre-gl-js/blob/main/CHANGELOG.md) draws Arabic without a plugin since 6.9.0 | **Still to be tested** |

**About rule 11.** Morocco moved to permanent UTC+0 on 20-9-2026 ([IANA](https://data.iana.org/time-zones/tzdb/NEWS)). A Node with the old time database still adds an hour. In a temperature history, that is a false datum.

**Not checked**
- `<bdi>` in stock Firefox and Safari. Obscura ignores it, so the mockup screenshots use Unicode controls; the Arabic mockup was verified with `<bdi>` in Chrome 159 and Gecko (Zen 1.28b) in H1-16 (`evidencias/2026-12-28/h1-16/`).
- I wrote the Arabic myself: it needs native review.
- Screen reader, keyboard and contrast. No real user has seen the mockup.

---

## 10. Dependencies and publication

Reference case: [TanStack, 2026](https://tanstack.com/blog/npm-supply-chain-compromise-postmortem) ([advisory](https://github.com/advisories/GHSA-g7cv-rxg3-hmpx)). The malicious packages came from the project's own publishing pipeline. **A valid provenance is not enough; waiting a few days does help.**

| Rule | pnpm | Go | Python (`uv`) |
|---|---|---|---|
| Exact version and lock file | `saveExact`, `pnpm install --frozen-lockfile` | `go.mod`, `go.sum` | PEP 723 in each script, exact version; **no `uv.lock`** |
| Hash of each package | `resolution.integrity` sha512 in `pnpm-lock.yaml` | `go mod verify` | **No hashes: known gap** |
| 7-day wait | `minimumReleaseAge: 10080` + [verify.py](../contracts/supply/verify.py) | [verify.py](../contracts/supply/verify.py) | `UV_EXCLUDE_NEWER=7 days` in `mise.toml` |
| No install scripts | `ignoreScripts`, `strictDepBuilds`, empty `allowBuilds` | They do not exist | Prefer compiled packages |
| Official registry only | `blockExoticSubdeps`, registry in `.npmrc`, `verify.py` | Official proxy | A single index |

**Checked gap:** with `--frozen-lockfile` there is no resolution, so a newly published version that is already in `pnpm-lock.yaml` is installed anyway. `verify.py` covers it.

**Python gap:** each script declares its dependencies with PEP 723 (`# /// script`) and an exact version, but there is no `pyproject.toml` or `uv.lock`, so there are no pinned hashes. `verify.py` checks npm and Go, not Python; the 7-day wait is applied by `UV_EXCLUDE_NEWER` in `mise.toml`.

| Moment | Control | Measured time |
|---|---|---:|
| On save | Format and `go vet` | 0.2 s |
| Every change, **blocks** | Packages, hashes, core and texts | < 5 s |
| | Acceptance with real PostgreSQL | 30–40 s |
| Every night, notifies | `govulncheck`, OSV, 80 deliberate breakages, races | about 2 min |
| Once a week | **A single** grouped update proposal | — |

- **Urgent patch:** while there is a single person, the 7-day wait is not bypassed and `exceptions.txt` stays empty. An exception requires a second person's approval (P-9), re-evaluated before the pilot.
- GitHub Actions: `.github/workflows/ci.yml`, `nightly.yml`, `pr-size.yml`, `pr-title.yml` and `codeql.yml` are pinned by SHA, with no `pull_request_target` and no credentials at build time. `mise run test` runs in CI on pushes to `main` and on pull requests. **CodeQL** runs as advanced setup in `.github/workflows/codeql.yml` (DL-48): it analyses `actions`, `go`, `javascript-typescript` and `python` on pushes to `main`, on pull requests, weekly and on demand, and publishes its SARIF results to the Security tab. Go uses `build-mode: manual` and builds only `contracts/go` with the mise-pinned toolchain, so the agent-skill Go templates under `.agents/` stay out of the database; default setup must stay disabled.
- Pinned versions (DL-36): **Go 1.27.5, Node 26.15.1, pnpm 12.30.1, PostgreSQL 18.7**, in `mise.toml` + `mise.lock` (DL-39). Node only builds and tests; it does not serve the web.
- Each version keeps its component list (CycloneDX) and its hash.
- New dependency: what it avoids writing and who maintains it. **The core allows zero.**

**Publishing without breaking [D].** 58 of 221 negative reviews blame an update.
1. First for the platform, then one customer, then everyone.
2. Rolling back means returning to the previous version, without touching the database. The schema **adds first and deletes in another version** (DL-41).
3. No function disappears without a replacement and a notice.
4. A version stops by itself if load errors or session closures rise.

---

## 11. From 2026 to 2050

| Piece | Verified fact | What we do |
|---|---|---|
| PostgreSQL | [5 years of support per version](https://www.postgresql.org/support/versioning/); 18 ends on 14-11-2030 | Upgrade at the latest every 4 years: about 6 times until 2050 |
| Go | [Support until two more versions are out](https://go.dev/doc/devel/release) | Upgrade every 6–12 months |
| MapLibre | 23 minor versions in 5 months | Pin the version and upgrade once a quarter |
| GPS week counter | With 10 bits it wraps to zero on **21-11-2038** (own calculation) | A badly made device will send dates from 19.6 years ago: they go to quarantine [P] |
| 32-bit clock | Exhausted on 19-1-2038 | We use 64 bits |
| Time zones | 6 versions of the IANA database in 2026 | Data in UTC; update the time database with each published version |
| Encryption | [NIST prepares the post-quantum transition](https://csrc.nist.gov/pubs/ir/8547/ipd) (draft) | Encryption lives in the adapter, never in the core |

**Five rules to get there**
1. **Contracts only grow.** Removing a field requires a new version and 12 months of coexistence.
2. **Identifiers are ours.** IMEI, MAC and slot are dated attributes, not keys.
3. **Time in UTC and explicit units** on every datum.
4. **Everything comes in an open format:** raw data with its specification, the rest in CSV and JSON with a schema.
5. **Annual replacement rehearsal.** An adapter is swapped in tests and the same acceptance tests must pass. A piece that has never been changed is not replaceable.

Nobody can foresee the technology of 2050. What can be ensured is that changing one piece does not force changing the others.
