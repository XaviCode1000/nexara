# Decisions

24 December 2026 · Replaces the previous record · What remains open: [QUESTIONS.md](QUESTIONS.md) · Sources: [SOURCES.md](SOURCES.md)

**Statuses**
- **Confirmed:** you said it. It is not changed without you.
- **Recommended:** I propose it with arguments. It governs until you change it.
- **Pending:** input from you, hardware or a third party is missing.

"Tested" means its test was run on 24-12-2026, always with a simulated GPS: [VERIFICATION.md](VERIFICATION.md). Figures from another date say so.

**What changed from version 3**
- **No confirmed decision has changed.** Section 5 shows the evidence against the most important ones.
- **Fixed in the code:** eight defects ([list](VERIFICATION.md#3-defects-found-and-fixed)).
- **New:** DL-32 to DL-38, what had to be pinned down to start programming.
- The JSON contract moves out of this document into [its own files](../contracts/json/).
- New on 25-12-2026: DL-41 (release, tags and rollback, Recommended) and DL-42 (P-4, P-5, P-6 and `alert.read`, **Confirmed**, amends DL-28).
- New on 26-12-2026: DL-43 (quality gate: golangci-lint and limits, **Confirmed**).
- New on 26-12-2026: DL-44 (PR size budget by review category, **Confirmed, tested**).
- New on 27-12-2026: DL-46 (PR-size measures the PR head; CodeQL default setup is the pinning exception, **Confirmed**).
- New on 27-12-2026: DL-45 (two-tier GPS simulation, **Confirmed**) and DL-47 (the tier-2 converter's unit test runs in the gate, **Confirmed**, amends DL-45).
- New on 27-12-2026: DL-48 (CodeQL advanced setup with a manual Go build of `contracts/go`, **Confirmed**, amends DL-46).
- New on 28-12-2026: DL-49 (no cuOpt/Colab CLI in product, build or CI; solvers behind a port when planning is in scope, **Recommended**, owner confirmation pending as P-12) · research in [CUOPT_COLAB.md](CUOPT_COLAB.md).

**Precedence:** your messages → [AGENTS.md](../AGENTS.md) → this document → the rest.

---

## 1. Summary: the 9 contradictions

| CC | Decision | Status | Reversible |
|---|---|---|---|
| 1 | Own ingestion in Go, a single binary | **Confirmed** | Language: expensive after 3 months |
| 2 | First delivery = a minimal vertical chain | **Confirmed** | Yes |
| 3 | The reading belongs to the sensor owner. The rest enters through a revocable, auditable permission | **Confirmed**, including the trailer position | **Very expensive**: rewrites history |
| 4 | RLS mandatory; the customer never supplies the organization | **Recommended**, tested | Expensive |
| 5 | JSON contract v1 (section 3) | **Recommended**, tested | Yes, per version |
| 6 | Key: device + time + fingerprint of the original bytes | **Recommended**, tested | Expensive |
| 7 | Fork live and late; threshold per device | **Recommended**, tested. Alert thresholds **confirmed** (DL-27) | Yes, it is configuration |
| 8 | ACK only after saving the raw packet; unknown IMEI → `00`; database down → silence and close | **Recommended**, tested with simulated GPS · real reaction **Pending** | Yes |
| 9 | Identity by MAC. MAC mode in the pilot | **Recommended** · device **Pending** | Medium |

---

## 2. The 9 contradictions, one by one

### CC-1 · Architecture and ingestion
**Decision.** Own TCP server and decoder. A single binary with separate modules. Traccar stays out of the data path: it only serves to compare results in tests.
**Why.** You confirmed own ingestion (D005–D007 and p. 42). The test backs it: Traccar 6.18.1 [confirmed records it did not save](../evidencias/2026-12-23/resultados_pruebas.md) in both of its configurations (23-12-2026, not repeated today).
**Language: Go, confirmed.** Rust remains as a possible replacement for the decoder, which is a pure function with test captures.
**Discarded.** NestJS + Traccar (p. 61–62). Its argument in favour was real: one language for one person. We sacrifice it for control of the ACK and binary parsing.

### CC-2 · Scope
**Decision.** Advanced architecture, small first delivery, which is now called **Milestone 1**:
> simulator → ingestion with ACK after persistence → decoder → database → isolated API → map and sensor → one rule with its alert

**Consequences.**
- The 47 "MVP" modules and the 167 checkboxes become a list of ideas, with no date.
- The 13–23 week estimate from the PDF is **cancelled**: it was calculated with Traccar.
- This delivery tests the core, but **is not sellable on its own**. Geofences, history and reports are missing.

### CC-3 · Tractor of X, trailer of Y
**Confirmed decision.** Sensor telemetry belongs to the owner of the sensor or asset. The tractor operator only sees it with explicit, revocable and auditable permission.

| Datum | Owner | Who else sees it |
|---|---|---|
| Temperature, humidity, magnet of Y's sensor | **Y** | X, only with Y's permission |
| Position, speed, ignition of X's GPS | **X** | Y, only with X's permission **(confirmed)** |
| **Raw packet** (mixes both) | **The platform, in custody** | **No customer.** Only support, with an access record |
| Reading captured by a GPS with no current assignment (trailer parked next to it) | Y, marked "unlinked" | Nobody else |

**What was implied and nobody had seen**
1. **The raw packet contains data from two companies.** Giving it to X would leak Y's temperature. Every export comes from already separated data.
2. **Ownership goes on each measurement, not on the message.** The same record can have two owners.
3. **Ownership is fixed on receipt** and stored in the row. Selling the trailer does not give away its past.
4. **Symmetric rule, confirmed:** seeing the position of Y's trailer is equivalent to seeing X's truck. Y needs X's permission; hitching it up does not grant it.
5. **Consequence for the interface:** without that permission, Y sees its temperature **without a map**. The screen must explain it, or it will look like a fault.

**Permission model:** who grants, to whom, which asset, which measurements, from, to, revoked by. Shared data starts at `valid_from` by measurement time, not arrival time (DL-42). Revoking also loses access to the history already seen, unless the contract says otherwise.

### CC-4 · Isolation
**Decision.** Two independent barriers: the application filters and PostgreSQL verifies with RLS. The organization comes **only** from the authenticated session. An `organization_id` sent by the client, an AI tool or an MCP is **rejected with an error**, not ignored.

**Rules, almost all born from the tests**
1. Without an organization set, 0 rows. Checked.
2. `ENABLE` and `FORCE ROW LEVEL SECURITY`. The application does not own the tables and is not a superuser.
3. **The application has no permissions on partitions.** With RLS only on the parent table, an accidental `GRANT` allowed reading **4,000 rows from 4 organizations**. Now each partition also carries its own RLS, with no policies: it gives 0 rows even if granted.
4. The request is opened with `security.open_request(...)` **inside the transaction**: it validates the session, writes the log and sets the organization. Without it, 0 rows ([schema](../contracts/sql/migrations/0001_schema.sql)).
5. The ingestion process uses another role, with no access from the API.
6. The suite walks all tables the API can touch: read, insert, modify and delete on another organization. A new table without a policy turns it red ([test](../contracts/sql/test_permissions.py)).
7. No new function can be executed without explicit permission. PostgreSQL opens them to everyone by default.
8. Disabling a user, or removing them from the organization, also cuts what they already had open.

**Measured cost:** reading 1,000 readings goes from 1.5–1.8 ms to 2.5–3.6 ms (p50). **Risk:** RLS disables spatial indexes; geofences are evaluated in the rules engine.

### CC-5 · Canonical contract
**Decision.** Contract v1 of [section 3](#3-json-contract-v1). What it fixes compared with p. 18–19:

| Missing in the PDF | Now |
|---|---|
| `processed_at` | `timestamps.processed_at` |
| Real measurement time | `measurements[].observed_at` + `observed_at_source`. For the EYE `unknown` applies: **Teltonika does not send it** |
| Recovered mark | `delivery.class` and `delivery.lag_ms` |
| Link to the original | `raw`: packet, index, byte offset and length, fingerprint |
| Gateway that observed it | `source.device_id` |
| **Sensor slot** | `subject.slot`. If it accompanies `ble_mac`, the MAC was inferred from the recorded configuration; it was not in the frame |
| Asset and organization | `context`, `null` on leaving the decoder and filled in afterwards |
| Device firmware | `source.device_firmware`, optional. It comes from the inventory, not from the frame. Needed to reprocess EYE in Name mode correctly |
| Fixed fields (`temperature_c`) | List of measurements: channel, value, unit, subject, quality |

### CC-6 · Idempotency
**Decision.** The key of a record is:

```
(device_id, device_time, hash)
hash = first 16 bytes of SHA-256( bytes of the AVL record, from Timestamp to the last IO )
```

**Why this way**
- It comes from the **bytes**, not the values: fixing the decoder creates no duplicates.
- It excludes header, CRC and record count: a resend grouped differently is still the same record.
- The time is inside the bytes, so a duplicate always falls in the same partition and the unique constraint works.
- Two different events at the same instant **are both kept**. Traccar's time filter would lose one.

**Checked:** 20,000 resends, 0 duplicates; same instant with different content, 1 new row.

**Duplicates per layer**

| Layer | Policy |
|---|---|
| Raw packet | Accepted. They are proof of what was received |
| Record | Unique constraint; discards are counted |
| Sensor reading | Inserted in the same transaction as its record. It does not need its own hash (saves 50 B per reading) |
| Reprocessing | Same key: **updates**, keeps decoder version and previous value |
| Alerts and notices | Own key: rule + asset + episode start |

**Known limits.** Changing the device from Codec 8 to 8E with pending data would generate different bytes and therefore duplicates. A resend being byte-identical is what is expected, but it is `PENDING VERIFICATION` with hardware.

### CC-7 · Live versus late
**Decision.** Every new record is saved. Then it forks:

```
if device_time > received + 5 min
   or device_time < received − 180 days → quarantine; does not touch state, visible history or alerts
late = (received − device_time) > threshold
threshold = max(5 min, 3 × expected device cadence)

current state  : updated only if the time is greater than the stored one and there is a valid position
live alert     : only if not late
late           : waits for the download to finish and evaluates the whole range in order
                 → "detected later" incident, one grouped notice, never an urgency
```

**Details that avoid false alarms**
- "For 5 minutes" is measured in **device time**.
- A gap larger than 2 cadences cuts continuity: the result is **"no data"**, not "correct".
- Teltonika devices send the newest first by default. Evaluating late data as it arrives would give results in reverse order; that is why it waits for the whole range.
- A temperature broken during an outage **is not silenced**: it is reported with its real time.
- The interface always shows the measurement time and the reception time if they differ.

The 180 days exceed the declared memory of an FMC130 (about 146) and cover the GPS week rollover bug, which sends dates from 19.6 years ago.

The 5 minutes and the factors 3 and 2 are **starting hypotheses**. They are adjusted with real data from each operator.

### CC-8 · ACK, unknown IMEI and database down

**Single rule: the ACK means "I am now responsible for this data".**

```
receive frame → validate length and CRC → INSERT raw → COMMIT → reply record count
                                                          └→ decode separately, in another transaction
```

Decoding outside the ACK keeps a decoder failure from blocking the device or losing the datum. Cost of saving and acknowledging: p99 0.62 ms (23-12-2026, not repeated today).

**"Saved" precisely:** `fsync` and `synchronous_commit` active. That survives a power cut, **but not the loss of the disk**. That is why there is a second server **in Algeria** with a continuous and **asynchronous from the first customer** copy (DL-26): the last seconds are exposed, with an alarm at 60 s delay. Synchronous is discarded: if the second server goes down, it would stop ACKs for everyone.

#### Problematic frames

| Frame | Response | Reason |
|---|---|---|
| Wrong CRC or incoherent record count | No ACK. On the third in a row, close | The device still keeps the datum |
| Correct CRC, content not decodable | **Save raw and ACK**; mark `decode_failed` | Without an ACK, the device would resend it endlessly and block the rest |
| Length above the configured cap (1,300 B; the official maximum is 1,280) | Close | Memory protection |
| `0xFF` byte between frames (*Network ping*) | Ignored, up to 64 in a row | It is Teltonika's connection keepalive |
| The month's partition does not exist | No ACK | It has not been saved. That is why DL-38 |
| Commands (codec 12–14) | Outside the first delivery | — |

#### IMEI not registered

| Case | Response | What is stored |
|---|---|---|
| Registered and assigned | `01` | Everything |
| Registered, in the warehouse | `01` | Under the platform. On assigning it, the customer **does not** inherit that past |
| 15 digits, unknown | **`00`** and close | Only the attempt: IMEI, IP, time and counter. **No telemetry** |
| Invalid format | Close without response | Counter per IP |
| Same IMEI on two connections | The new one wins | Alert if they alternate: possible clone |
| Suspended customer | `01`, no access to the panel *(proposal)* | Everything. The time limit is your business decision |

- **Why not accept and put in quarantine:** acknowledging would make the device erase data with no legal owner, and anyone could fill your disk.
- **So that it almost never happens:** IMEIs are loaded in batches **before** installing. Unknown attempts appear on a screen with a "register" button.
- **`PENDING VERIFICATION`:** what your GPS does after a `00`: whether it keeps the records, when it retries and whether it sleeps. **If it erased them, this policy would change.**
- **An IMEI is not a secret.** It identifies, it does not authenticate. Compensate with a SIM on a private APN and detection of impossible jumps. TLS depends on encryption authorisation.

#### PostgreSQL down

| Step | Action |
|---|---|
| 1 | The transaction fails or exceeds `SaveFor`: **5 s** in production. Tests use 2 s to go faster |
| 2 | **Silence.** Neither a partial ACK nor `0`: a different number causes an immediate resend |
| 3 | Close connections and reject new ones; probe the database every 5 s |
| 4 | Immediate notice to the operator through a channel that does not depend on the database |
| 5 | On return, admit devices in batches. After 4 h, 1,000 devices bring about 480,000 records |

**There will be no local disk queue in the first delivery.** The GPS already is that queue: an FMC130 declares 422,400 records, about **146 days** at one every 30 s. A second local copy would create another source of truth to back up and reconcile.
**Price we pay:** during the outage the map freezes and resending spends SIM data.
**When it is reconsidered:** a model that stores less than 72 h, or two outages of more than 1 h in a month.
`PENDING VERIFICATION`: your model's memory.

**Acceptance test.** The scenarios that made Traccar fail run against our ingestion in every suite. **Result with simulated GPS:** 2,400 acknowledged = 2,400 saved after sudden cuts with 60 devices; with the database stopped, 3 of 3 on resend ([tests](../contracts/README.md)).

### CC-9 · Unknown GPS and EYE reading mode
**Decision.** It does not block the software: we move forward with a simulator. **It does block** promising temperature to a customer.
- **Identity:** always the MAC. The name is just a label. In MAC mode **the frame carries the slot (1 to 4), not the MAC**: it is inferred from `security.slot`, which stores dates and the last verification.
- **Sensor installed and not registered:** recorded in `security.unlinked_slot` and recovered from the raw data when registering it, within 90 days.
- **Pilot:** MAC mode, up to 4 sensors.
- **More than 4:** Name mode **only with parameter 15 (MAC) active**.
- `Data Clear Period` ≠ 0. With 0, a dead sensor would keep sending its last value.
- An unregistered MAC is never assigned to an organization by itself.
- **Firmware in the inventory.** In Name mode, temperature changed byte order: *little endian* in 03.28.04.rev.203, *big endian* since rev.204. Without that version, the datum can be read wrong. MAC mode does not carry this warning in the documentation.
- **Range.** Teltonika gives 80–100 m in open field and **10–15 m reliable in metal trailers**. A sensor at the back may not be read from the cab: test before promising. If it fails, the GPS will have to go in the trailer.
- **Battery not replaceable.** From 1 to 5 years depending on the emission rate (every 1 s or every 10 s, at 2 dBm). Each sensor carries a registration date, battery state and replacement.

---

## 3. JSON contract v1

[Schema](../contracts/json/telemetry.record.v1.schema.json) · [Example](../contracts/json/telemetry.record.v1.example.json) · [Check](../contracts/json/validate_contract.py)

- One message per AVL record. It is internal: no customer sends it.
- The decoder delivers `context: null` and the sensor as `ble_slot`, because that is all there is in the frame. Afterwards the context is filled in and the MAC resolved, **keeping `slot`** so that it is visible that it is an inference.
- The example comes from a frame in the official format. Its second sensor returns 25000, which Teltonika documents as an error, and **is not** published as 250 °C.

**Versioning.** A new optional field keeps the version. Removing, renaming or changing a meaning creates v2, and both coexist for as long as raw retention lasts.

---

## 4. Other decisions

| ID | Decision | Status | Discarded alternative | What would change it | Reversible |
|---|---|---|---|---|---|
| DL-10 | PostgreSQL 18 + PostGIS, native monthly partitions. PostGIS is not needed in Milestone 1 | Recommended; partitions tested | TimescaleDB: its compression clashes with RLS | That TimescaleDB allows it, or exceeding 500 GB hot | Medium |
| DL-11 | React + Vite + TanStack Query, Router and Table. A single page, no SSR or TanStack Start | **Confirmed** | Svelte 5: lighter, less RTL solved | — | Expensive |
| DL-12 | MapLibre 6.22.0 + PMTiles on our own server. Arabic no longer needs a plugin | Recommended | Google, Mapbox: foreign exchange and data outside | Needing traffic or exact addresses | Easy |
| DL-13 | Own *outbox* in PostgreSQL with `SKIP LOCKED`, no broker or library | Recommended. The mechanism is tested in ingestion; the notice queue does not exist yet | River: another dependency for something that already works. NATS, Kafka | More than one ingestion node | Easy |
| DL-14 | VictoriaMetrics, VictoriaLogs, Grafana; OpenTelemetry as contract | Recommended | Loki + Tempo + Mimir | Embedding panels in the product | Easy |
| DL-15 | TCP only with 8 and 8E. Device ACK in **AVL** mode (parameter 1004 = 1). With 0, the device takes the datum as delivered without waiting for our ACK | Recommended | UDP from the start | A customer with UDP-only devices | Easy |
| DL-16 | Hosting in Algeria, no foreign managed services | Recommended, **required by the tender** | European cloud | Selling in another country: another installation | Medium |
| DL-17 | Retention **per organization and per data kind**. Initial: **raw 90 days (confirmed)**, positions 12 months, summaries 3 years. **Pharmacy profile: temperature, humidity, calibrations and reports, 5 years** | Raw: **Confirmed**. Rest: recommended, confirm with legal adviser | Global constant | [Arrêté of 30-9-2025, art. 13 and 29](https://joradp.dz/FTP/jo-francais/2026/F2026018.pdf). That the temperature history is a "document" is my interpretation. The 1-year limit in Morocco is `PENDING VERIFICATION` | Easy to extend, **impossible to recover what was deleted** |
| DL-18 | No video or microphone | Recommended, **prohibited by the tender** | — | Another country | Easy |
| DL-19 | Engine cut-off outside the first delivery | Recommended | Include it now, like local rivals | Roles, auditing and double confirmation finished | Easy |
| DL-20 | A new decoder is compared with Traccar using the same captures | Recommended | Trusting only the wiki, which has errata | — | Easy |
| DL-21 | Python only with `uv` | **Confirmed** | `pip` | — | Easy |
| DL-22 | **Access log not modifiable, 1 year minimum.** Records registrations, changes, **reads**, exports and deletions. With a separate query role | Recommended, **required by the tender (art. 23) and Law 25-11 (art. 41 bis 3)** | Recording only changes | The regulation of the law, which I did not find | **Expensive:** what is not recorded is not recovered |
| DL-23 | Export for ARPCE (customers, beacons, tariffs, installed equipment, in stock and faulty) and customer registration with verified identity **before** activating the service | Recommended, **required by the tender (art. 22 and 29)** | Prepare it when they ask | — | Easy |
| DL-24 | JavaScript dependencies: exact version, only from the lock file, no install scripts, 7-day wait and build without credentials. `pnpm install --frozen-lockfile` does not apply the wait to what is already locked: [verify.py](../contracts/supply/verify.py) covers it | Recommended, tested | Automatic update | — | Easy |
| DL-25 | Web: only Obscura, and every source carries a date, type and validity in `SOURCES.md` | **Confirmed** | Quoting search-engine snippets | — | Easy |
| DL-26 | **Two servers from the first customer**, continuous asynchronous copy and restore rehearsed every month | **Confirmed** · not set up | One server: 246 DA less per vehicle with 100, but a broken disk loses already acknowledged data | — | Easy |
| DL-27 | **Initial alerts:** 10 min to open, 10 min to close, 0.5 °C margin | **Confirmed** · tested | Notifying on every reading | Pilot data | Easy, it is configuration |
| DL-28 | **30-day session per device, revocable.** Second factor only for administering and exporting | **Confirmed**, amended by DL-42 · tested in the database | Daily expiry, the complaint from 33 reviews | A real session theft | Easy |
| DL-29 | **Four-level hierarchy written; in v1 only platform and customer act.** Switch off by default | **Confirmed** · tested | Writing it when the first distributor arrives | First distributor. Before that, decide whether it sees its customers without their permission | Turning it on migrates no data |
| DL-30 | **The server sets the time offset**; 24 h time and 0–9 figures forced | Recommended, tested | Trusting the browser: in Morocco it gives an extra hour since 20-9-2026 | — | Easy |
| DL-31 | **A month of raw data with undecoded or errored packets is not deleted automatically.** The deduplication key lives longer than the raw data | Recommended, tested | Deleting by date without looking | Lack of disk | Easy |
| DL-32 | **The product grows inside `contracts/go`**, in `cmd/`. A single module and a single binary, `gps`, with subcommands: `ingest`, `decode`, `rules`, `tasks`, `api`, `migrate` | Recommended, not tested | New repository: the contracts would have to be duplicated or published, and `go mod verify` fails with a local `replace` | That the folder name bothers you | Easy |
| DL-33 | **Numbered SQL migrations, forward only.** `schema.sql` is the first one. `gps migrate` applies them, with a lock and version table | Recommended, tested | External tool: a dependency for about 40 lines. Automatic ORM migration: there is no ORM | More than one person changing the schema at once | Easy |
| DL-34 | **Password with Argon2id** (19 MiB, 2 passes, 1 thread) and cookie `__Host-`, `HttpOnly`, `Secure`, `SameSite=Lax`. The token is random and the database stores only its SHA-256 | Recommended. The database part is tested; the rest does not exist | JWT: cannot be revoked immediately, and DL-28 requires it | Sign-in with a company account (SSO) | Medium |
| DL-35 | **Server inactivity close: 360 s**, more than the factory *Open link timeout* (300 s). Whoever does not send their IMEI in 10 s is closed | Recommended, not tested | 30 s, what the tests use: it would cut healthy devices | Measure with the real GPS | Easy, it is configuration |
| DL-36 | **Pinned versions:** Go 1.27.5, Node 26.15.1 (active LTS "Lithium"), PostgreSQL 18.7 (minimum 17.12), pgx 5.13.0, psycopg 3.3.2, pnpm 12.30.1 | Recommended, tested | Node 24 went into LTS maintenance: 26 is the active LTS until 30-4-2029. Go 1.27.0: 21 security advisories in its standard library. PostgreSQL 19: released 5 weeks ago | A security advisory | Easy |
| DL-37 | **One HTTP request = one transaction**, opened with `security.open_request`. Identity is never set on the connection | Recommended, tested in the database | Setting it per session: with a connection pooler, the next request inherits the previous identity | — | Expensive |
| DL-38 | **Daily tasks use their own role, `app_tasks`**, which can only create partitions and retire raw data. Alarm if fewer than 40 days of partitions remain | Recommended, not tested | Having ingestion do them: it would have permission to delete whole months | — | Easy |
| DL-39 | **mise is the development environment and task manager**: `mise.toml` + `mise.lock` pin Go 1.27.5, Node 26.15.1, pnpm 12.30.1, Python 3.14, uv 0.14.0 and PostgreSQL 18.7 (conda-forge); `[env]` exports `PG_BIN`, `PG_DSN`, `PG_CTL` and `UV_EXCLUDE_NEWER=7 days`; the tasks `test`, `test-all`, `quick`, `mockup`, `db` and `db-stop` are the entry points. Development is on **Fedora 45 (Linux)**, which answers P-2 | **Confirmed** · tested on Fedora 45 | Installing Go, Node, uv and PostgreSQL by hand (apt/curl) | Another environment manager | Easy |
| DL-40 | **Interface package manager: pnpm 12.30.1** instead of npm. The policy lives in `pnpm-workspace.yaml` (`saveExact`, `engineStrict`, `ignoreScripts`, `strictDepBuilds`, empty `allowBuilds`, `minimumReleaseAge: 10080`, `minimumReleaseAgeStrict`, `trustPolicy: no-downgrade`, `blockExoticSubdeps`) and `.npmrc` carries only the registry. `verify.py` reads `pnpm-lock.yaml` | **Confirmed** · tested | npm 11 with `package-lock.json`; Bun 1.5; aube 2.13.0 (8 months old) | That pnpm breaks the supply gate or that H1-17 does not justify it | Easy |
| DL-41 | **Annotated `vX.Y.Z` tags on `main`**. `v0.1.0` when `demo.sh` passes 3 times, `mise run test-all` passes and CI is green, all on the same commit; not sellable. Production deploys only from tags; `gps version` reports version, commit and build date. Rollback returns to the previous tag without touching the database. Migrations expand before they contract. The binary requires a minimum schema version, tolerates later compatible migrations and refuses to start if the database records a later incompatible one. Last resort: restore the daily backup (up to 24 h of acknowledged data lost). PITR is evaluated before the pilot | Recommended, not tested | Tagging after hardware tests; down migrations | First pilot deployment | Easy |
| DL-42 | **Session, support second factor, permission start and alert log (P-4, P-5, P-6, `alert.read`), amending DL-28.** (a) Absolute session cap of **90 days from sign-in**, even when in use; the **30-day inactivity expiry** is kept, so `expires_at` may never exceed 90 days from `created_at` nor 30 days from `last_seen_at`. (b) The **support account requires a second factor always**, including reads, valid **12 h**; other users keep it only for `export` and `admin.*`. (c) A shared permission shows only measurements **taken from its `valid_from`**, even if they arrived later. (d) `alert.read` is the closed action for reading alerts; `write` is used for "I'm on it" | **Confirmed** · tests in H1-04 | Endless renewal; second factor only for admin and export; history before permission start; logging alert reads as `asset.history` | First pilot deployment | Easy |
| DL-43 | **Quality gate: `golangci-lint` 2.16.0 pinned in `mise.toml`/`mise.lock`** (released 2026-12-09, 7-day wait met; avoids writing manual static checks; maintained by the golangci-lint project). Thresholds: file size **500 lines**; `funlen` 80 lines / 50 statements (`ignore-comments`); `gocognit` 20; `nestif` 5; `nolintlint` `require-explanation` and `require-specific`; tests excluded from `funlen`, `gocognit` and `nestif`. **No allowlist.** `contracts/sql/migrations/` is exempt from the size limit only (suppression comments still checked) because applied migrations are immutable; new migrations split at write time into consecutive forward-compatible migrations. **No suppression comments** (`//nolint`, `# noqa`, `# type: ignore`, `eslint-disable`, `biome-ignore`, `@ts-ignore`, `@ts-expect-error`): fix the code or ask the owner. Enforced by `contracts/test.sh` (`golangci-lint` and `quality limits` steps) and CI's required `suite`; `mise run lint` runs the same pair. `contracts/go/.golangci.yml` and `contracts/quality/` are the owner's rules, never changed to make a check pass. **Deferred tools and triggers:** jscpd when UI/TS grows (H1-04) or code exceeds ~10k lines (`--baseline-from-ref origin/main --fail-on-new-clones` and `fetch-depth: 0`); Biome when React/TS starts (H1-04); Ruff when Python grows or `pyproject.toml` appears; Squawk when several new migrations accumulate (verify mise registry, `-- compatibility:` directive and 7-day wait); gitleaks only if GitHub secret scanning/push protection is missing, or custom rules/history are needed; govulncheck already runs nightly and is not duplicated; SonarQube/Codacy/Qodana not while the project is one person and the local + CI gate covers its needs | **Confirmed** · enforced by `contracts/test.sh` | Manual static checks; raising limits or adding suppressions; an allowlist of exceptions | Raising a threshold, the deferred list's triggers or a new linter need | Easy |
| DL-44 | **PR size budget by review category, not raw lines.** Metric: `additions+deletions` per file between the merge base and the head (`git diff --numstat -M50%`, from git, never from the GitHub files API, which paginates at 30 and undercounted a 124-file PR by 25%), classified by basename into `code` (`.go`, `.py`, `.sh`, `.mjs`, `.js`, `.ts`, `.tsx`, tests excluded), `tests` (`*_test.go`, `*_test.py`, `*_test.mjs`, `*_test.js`, `test_*.py`, `testdata/`), `data` (`.sql`, `.json`, `.yml`, `.yaml`, `.toml`), `docs` (`.md`) and `noise` (lockfiles, `evidencias/`, binaries); a whole-file deletion counts as **1 line** and a rename is classified by its **new** path. Warn/block: `code` 300/400, `tests` 500/900, `data` 150/300, and their sum `raw` 600/1,500; `docs` and `noise` are reported only and never counted in `raw`. The `size:exception` label downgrades a block to a warning and requires one line of justification in the PR body. Thresholds are constants in `contracts/quality/pr_size.py`; **no allowlist file**, same rule as DL-43. Enforced by `mise run size` **before opening a PR**; `.github/workflows/pr-size.yml` reports the same table in the PR step summary under `pull_request` with read-only permissions, applying `size:exception` from the PR labels and never failing on a size block (an environment error still fails). It is **not** in `contracts/test.sh` (the suite does not fetch a base ref) and **not** a required check. Calibrated on the 11 PRs of 24-26 December 2026: `code` never exceeded 385 lines, and the budgets would have warned on #6 and #9 without blocking either (only the initial scaffold #1 exceeds the `raw` block, as expected). **Discarded:** a raw 400-line cap (it would have blocked two test-dominated PRs and pushed tests away from their code); Cisco's 400 as a hard gate (it is a review-session limit, and the repository that popularised it merges 34% of its PRs above it); splitting a test from the code it proves; an allowlist of exceptions | Confirmed, tested | A raw 400-line cap; enforcing it in CI today; counting lines with the GitHub API | A second contributor (the check becomes required), or a `code` warning on a change that reads as one unit | Easy |
| DL-46 | **PR-size measures the PR head, and CodeQL default setup is the one exception to SHA pinning.** `.github/workflows/pr-size.yml` passes `github.event.pull_request.head.sha` through `env` (never interpolated into `run:`) as `--head`, so a PR whose base moved after its last push reports its own numbers instead of the merge commit's; `--base` stays `github.event.pull_request.base.sha` and the script keeps its informational behaviour (exit 1 is a size block, only an environment error fails). CodeQL runs as **default setup**: a dynamic workflow managed by GitHub, not a file in the repository, so it cannot be pinned by SHA. It analyses `actions`, `go`, `javascript-typescript` and `python` on pushes to `main`, on pull requests and weekly, with SARIF results in the Security tab. `ci.yml`, `nightly.yml`, `pr-size.yml` and `pr-title.yml` stay pinned by SHA | **Confirmed**, amended by DL-48 | Measuring `HEAD` under `pull_request` (the merge commit silently includes base changes); a committed advanced CodeQL workflow just to keep a uniform pin | Replacing default setup with an advanced (committed) CodeQL workflow | Easy |

| DL-45 | **Two-tier GPS simulation (amends the scope reading of DL-32/DL-39, not their substance).** Tier 1, internal: `contracts/go/internal/simgps` + `cmd/simulator`, deterministic by seed, for acceptance tests and load — it gates CI and never changes its role. Tier 2, external: a realistic Teltonika device emulator for development and demos (`mb_gps_emulator` pinned by commit, MIT, GraphHopper self-hosted on the Geofabrik Algeria extract, Toxiproxy for mobile-network impairment; see [DEV_SIMULATOR.md](DEV_SIMULATOR.md) and research `evidencias/2026-12-27/gps-simulator-tools.csv`). Tier-2 tools live **outside** `contracts/go` and outside the product binary: clones, downloads, graph cache and virtual-device databases under `tools/devsim/` are git-ignored; only the setup scripts, compose file and runbook are committed. Versions are pinned (commit SHA, release tag, image tag) and inventoried in [SOURCES.md](SOURCES.md) (DL-25); `mise` remains the product stack (DL-39) — dev-only services are not added to `mise.lock`. Binding is localhost only: the emulator web UI has no authentication and no tier-2 port is ever published beyond loopback (SECURITY). Tier 2 never gates a merge, except the converter's stdlib unit test (amended by DL-47); tier 1 is never used for demos. **Why:** tier 1's circular route cannot develop map, rules or ingestion against realistic movement; a phase with no physical GPS still needs road speeds, braking, ignition events, offline buffering and network outages. **Discarded:** replacing tier 1 (tests must stay byte-reproducible), cloud emulators that require an Internet-reachable ingestion port (Telemify — conflicts with SECURITY and DL-16), middleware emulators that speak REST/MQTT to a third-party platform instead of Codec 8/8E TCP (flespi TrackBox — CC-1), and simulators with no license (dameg, simteltonika — cannot fork or patch the EYE gap, R02 in the research CSV) | **Confirmed 2026-12-27** (owner approved the research plan in `evidencias/2026-12-27/gps-simulator-tools.csv`), amended by DL-47 | Replacing the internal simulator; cloud/third-party in-path emulators; unlicensed code | **Arrival of the physical GPS:** tier 2 keeps being useful for regression scenarios, but its profiles must then be reconciled field-by-field with captures from the real device (QUESTIONS hardware tests) | Easy to stop (delete the ignored directories); the committed scripts are the only residue |
| DL-47 | **The tier-2 converter's unit test runs in the gate (amends DL-45).** `tools/devsim/fcd_to_codec8e.py` is committed code, so its test (`tools/devsim/fcd_to_codec8e_test.py`, Python stdlib only: no clone, no network, no Docker) is a step of `contracts/test.sh`. What DL-45 keeps out of the gate is the tier-2 runtime — the emulator clone, GraphHopper, SUMO, Toxiproxy and their downloads | **Confirmed 2026-12-27** (owner) · runs in `contracts/test.sh` | Leaving 152 lines of committed converter code with no gate, the hole DL-45 was read to allow | The test stops being stdlib-only or starts needing the clone | Easy |
| DL-48 | **CodeQL advanced setup with a manual Go build of `contracts/go` (amends DL-46).** `.github/workflows/codeql.yml` replaces default setup: pinned actions (`actions/checkout`, `github/codeql-action/init` and `analyze` by SHA), matrix `actions`, `go`, `javascript-typescript` and `python`. Go uses `build-mode: manual` and runs `go build ./...` inside `contracts/go` with the mise-installed Go 1.27.5 (init wraps the `go` on PATH for tracing; `mise exec` would bypass that wrapper), so the Go autobuilder never scans the agent-skill templates under `.agents/` (stray `.go` files outside every module) and the `go/autobuilder/go-files-found-but-not-processed` diagnostic disappears. Default setup stays **not configured**; the workflow runs on pushes to `main`, pull requests, weekly and `workflow_dispatch`, with least privilege (`security-events: write`, `actions: read`, `contents: read`, `packages: read`). Test code (`_test.go`) remains unanalysed, as with default setup | **Confirmed** | CodeQL default setup (no custom build command on a personal repository: the `github-codeql-config-file` property is organization-only); renaming the skill templates to silence the diagnostic | A Go module covering `.agents/`, or default-setup configuration files available on personal repositories | Easy |
| DL-49 | **No NVIDIA cuOpt and no Google Colab CLI in the product, the build or CI (28-12-2026; research in [CUOPT_COLAB.md](CUOPT_COLAB.md), evidence in [`evidencias/2026-12-28/cpu_vrp_baseline.log`](../evidencias/2026-12-28/cpu_vrp_baseline.log)).** cuOpt is real and capable (Apache-2.0; routing `DataModel` with capacity dimensions, time windows, breaks and order–vehicle matching at `v26.10.01`) The full surface mapped in [CUOPT_COLAB.md](CUOPT_COLAB.md) §3.5–3.7 (LP/QP mature, MIP/QCQP/SOCP beta, server/batch/initial-solution/distance-engine routing, EARLI and agent skills) and the future-services catalog in its §7.2 (installer/field-service scheduling, maintenance and calibration planning, delivery planning and dynamic re-planning, inventory distribution, multi-objective choices, batch planning) is an **option register, not a roadmap**: each service needs its own scope decision, data model and validator. But Nexara has no orders model to optimize (Milestone 1 excludes trips), its routing solver is a time-limited heuristic whose Python `SolverSettings` has no seed, and its wheel closure is the RAPIDS stack under wildcard `26.10.*` pins. The Colab CLI (`google-colab-cli` 0.8.1, created 2026-04-17, Python ≥ 3.12) runs each job on a fresh ephemeral VM behind a personal Google OAuth account, with a 30 s idle timeout and compute-unit entitlements: it cannot gate a change (CI is GPU-less and credential-free) and must never receive customer data (DL-16, Law 18-07). **Decision:** (a) neither tool enters product, build or CI; if route planning enters scope (P-12), the solver sits behind a `RoutePlanner` port with a CPU adapter as default candidate (baseline matched brute-force optima on 2 CPU cores, evidenced 28-12-2026), the matrix builder fed by self-hosted GraphHopper (DL-45), and an independent validator proving every plan before dispatch; cuOpt may compete in a time-boxed fictitious-data spike outside the gate (DL-45 pattern) and, in production, only as the self-hosted server inside the Algerian two-server model (DL-26). (b) No natural-language agent in the trusted path: CC-4 rejects organization from any AI tool, and a silently mis-formulated model passes solver-side shape validation; an agent may draft outside the path under mandatory ambiguity handling, never dispatch. (c) Writing our own VRP metaheuristic remains discarded (CC-1 economy) | Recommended · owner confirmation pending (P-12) | cuOpt via the Colab CLI in the development pipeline now; cuOpt or Colab anywhere in production; NL-to-model agent dispatch; rolling our own routing solver | P-12 approves planning scope **and** spike measurements show the CPU adapter missing latency/quality budgets at pilot scale, or a paying customer funds planning with a GPU host in Algeria (DL-26) | Easy (docs and evidence only until a spike is approved) |

**About DL-17.** Three effects on the design: sensor readings and positions go in **separate tables**, to delete them at different rates; each sensor's calibration certificate is stored with its dates; and the size is manageable, on the order of 1 GB per vehicle in 5 years with 4 sensors `[I]`.

**About DL-22.** Recording every reading row by row would sink performance. **The request** is recorded: who, which organization, which asset, which interval, when and from where. The database writes it when opening it (`security.open_request`), so the API cannot forget it. The live map leaves one row every 5 minutes.

---

## 5. Evidence against

What I found **against** each important decision, and why it is kept. "Measured" is from 24-12-2026.

| Decision | Against | What we do |
|---|---|---|
| **CC-1** Own ingestion | Teltonika has errata and special codes that Traccar already knows. Today one appeared: the `0xFF` byte broke our frame (measured) | Kept. DL-20: compare each decoder with Traccar using the same captures |
| **CC-4** RLS | With RLS, [an index is not used if its operator is not `LEAKPROOF`](https://www.postgresql.org/docs/18/rules-privileges.html). Foreign keys [always bypass it](https://www.postgresql.org/docs/18/ddl-rowsecurity.html). It has had bugs in 2026, such as [CVE-2026-120154](https://www.postgresql.org/support/security/CVE-2026-120154/). Reading costs between 1.6 and 2.3 times more (measured) | Kept. Minimum version required by the schema itself, geofences outside SQL and API with no access to partitions |
| **CC-6** Fingerprint of the bytes | Nobody has checked that the GPS resends identical bytes | Kept. First hardware test |
| **CC-8** ACK after saving | [Parameter 1004](https://wiki.teltonika-gps.com/view/FMC130_Parameter_list) at 0 cancels our guarantee: TCP's ACK is enough. With a *Duplicate* server, it erases only if both confirm | Kept. 1004 = 1 and no *Duplicate*, checked on every installation |
| **CC-9** MAC mode | At most 4 sensors, and the frame does not carry the MAC. There is [EYE firmware](https://wiki.teltonika-gps.com/view/BTS_firmware_errata) with a bug that can leave it mute | Kept for the pilot. Record each sensor's firmware |
| **DL-10** Monthly partitions | If one is missing, **all ingestion stops** (measured with the clock on 1-1-2027) | Kept, with DL-38 |
| **DL-11, DL-24** React and pnpm | [TanStack attack in 2026](https://tanstack.com/blog/npm-supply-chain-compromise-postmortem) from its own publishing pipeline (read on 23-12) | Kept. 7-day wait and no scripts. `pnpm audit`: 0 advisories today |
| **DL-13** Queue in PostgreSQL | A long transaction [degrades the queue](https://brandur.org/postgres-queues). At our scale it was not conclusive (measured) | Kept. No transaction longer than 30 s |
| **DL-26** Asynchronous copy | PostgreSQL warns that it [can lose the last acknowledged data](https://www.postgresql.org/docs/18/warm-standby.html), and the GPS will already have erased it | Kept: it is what you accepted. Alarm at 60 s delay |
| **DL-28** 30-day session | NIST recommends [30 days maximum **in total**](https://pages.nist.gov/800-63-4/sp800-63b.html) with a single factor. OWASP asks for [an absolute cap and to justify it](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/en/0x16-V7-Session-Management.md) (7.1.1 and 7.3.2). Ours renews without end | **Amended by DL-42:** absolute cap of 90 days from sign-in; the 30-day inactivity expiry is kept |

---

## 6. The 12 inherited points

**Label on all: `UNVERIFIED HYPOTHESES AGAINST PRIMARY SOURCE`.**
They criticise `Dossier_Teltonika_EYE_GPS.pdf`, which is not available. I use them as a risk list: they are worth it for their logic, not because I checked that the dossier said that.

| ID | Inherited point (PDF pages) | What we do | Is there independent backing? |
|---|---|---|---|
| HD-01 | Several incompatible "MVPs" (51) | CC-2 | Yes: it repeats within the PDF itself |
| HD-02 | GPS-centric model, not asset-centric (51–52) | CC-3, CC-5: asset with historical assignments | Not needed: it is a design criterion |
| HD-03 | Two sensors with the same name (52–53) | CC-9: MAC | **Yes**, Teltonika wiki. New nuance: Name mode **can** carry the MAC |
| HD-04 | Deduplicating by time loses data (53–54) | CC-6 | **Yes**, our own test |
| HD-05 | ACK before saving (54) | CC-8 | **Yes**, reproduced in Traccar |
| HD-06 | "95 % online" badly defined (54–55) | Silence regarding each device's cadence | No |
| HD-07 | Offline datum treated as current (55–56) | CC-7 | **Yes**: Teltonika sends the new first by default |
| HD-08 | Alerts without states (56–57) | **Resolved in the engine:** open, closed, no data, silenced and detected later. The process that runs it is missing | **Yes**, our own test |
| HD-09 | Isolation only in the application (57) | CC-4 | **Yes**, our own test, and with leaks even using RLS |
| HD-10 | EN 12830 simplified (58) | Outside the first delivery. Do not use that label commercially. The Algerian law as read asks for "qualifié et étalonné" equipment, without citing that standard | **Partial**: Teltonika reserves it for another variant. I did not read the standard |
| HD-11 | Latency badly calculated (58–59) | Measure per segment: device, network, server, screen | No. Requires hardware |
| HD-12 | Empty in UX (59) | **Resolved in contract and mockup:** five flows, three of them drawn. Not tested with users | Yes: the PDF has two different navigations |

---

## 7. Current assumptions

| ID | Assumption | If it is false |
|---|---|---|
| S-01 | p. 1–42 prevail over p. 42–72 | Changes little: the decisions are already here |
| S-02 | Where `AGENTS.md` and the PDF clash, `AGENTS.md` governs. The original was not among the files: today's is new | — |
| S-03 | "Vehicles" includes trailers | CC-3 loses urgency, not validity |
| ~~S-04~~ | Distributor → subdistributor → customer hierarchy | **Closed:** see DL-29 |
| S-05 | The diagnosis of the dossier is correct | It is reviewed if you provide the file |
| S-06 | A device that does not receive an ACK keeps and resends the record. **Teltonika's documentation supports it**; the real device is missing | **The CC-8 policy falls.** First hardware test |
| S-07 | 4 sensors per trailer at most in the pilot | Forces Name mode |
| ~~S-08~~ | The 30 session days count **without use**; using it renews it | **Closed:** see DL-42 (90-day absolute cap added) |
| ~~S-09~~ | The second factor lasts 12 h on that device | **Closed:** see DL-42 (always for support) |
| S-10 | The DL-27 thresholds work the same in pharmacy and food | Values per cargo type |
