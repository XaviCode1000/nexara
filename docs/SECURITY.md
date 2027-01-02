# Security

24 December 2026 · Tests: [VERIFICATION.md](VERIFICATION.md) · Tasks: [BACKLOG.md](BACKLOG.md)

**Statuses**
- **Tested:** run on 24-12-2026, with a simulated GPS.
- **Pending:** does not exist yet. The task that builds it is listed.
- **Requires:** a real GPS, a third party or a decision by you.

**Conclusion:** the database is well defended and tested. TCP ingest, the API and operations **are not yet**. Nothing should be exposed to the internet before closing H1-12 and H1-15.

The `Test…` tests are in [contracts/go](../contracts/go/) and are run with `./test.sh`. "Permissions" is [test_permissions.py](../contracts/sql/test_permissions.py).

---

## 1. Threats

| # | Who and what | Damage | Main defence | Status |
|---|---|---|---|---|
| 1 | A customer tries to see another's data | Loss of trust | RLS in the database | **Tested** |
| 2 | A mistake of ours in the API opens someone else's data | Same | The database decides, not the API | **Tested** in the database; H1-15 in the API |
| 3 | **Someone who knows an IMEI sends false positions** | False history | Operator's private network or TLS | **Open.** Confirmed to work |
| 4 | **Thousands of connections or invented IMEIs** | No service | Total and per-IP cap, unknown-IMEI row cap | **Tested.** H1-07 |
| 5 | Stolen session | Reading one company; **all** of them if it is support | Revocable, second factor for exporting | Partial. [Pending decision](QUESTIONS.md) |
| 6 | Malicious npm/pnpm package | Control of the website or the computer | 7-day wait, no scripts | **Tested** |
| 7 | The disk breaks | Data already deleted from the GPS | Second server and backups | **Pending**, pilot |
| 8 | Ourselves: one month without a partition | Reception stops | Daily task with an alarm | **Tested.** H1-08: `gps tasks` runs `security.ensure_partitions` and `security.retire_raw` daily as `app_tasks`, and logs an error when fewer than 40 days of partitions remain or a month cannot be retired |

---

## 2. TCP ingest

| Control | Status | Test or task |
|---|---|---|
| ACK only after writing to disk | Tested | `TestSuddenDeathUnderLoad`: 2,400 confirmed = 2,400 stored |
| Database down: silence, never "I don't know you" | Tested | `TestDatabaseStopped`, `TestUnknownImeiAndDatabaseDownDiffer` |
| Frame size cap and CRC | Tested | `TestCorruptFrameNoAckAndUndecodableWithAck` |
| The decoder does not crash on garbage | Tested | `FuzzDecode`: 1.9 million inputs in 90 s, 0 crashes |
| `0xFF` pings allowed and capped | Tested | `TestPingDoesNotBreakFrame` |
| Absurd time → quarantine | Tested | `TestAbsurdDateDoesNotBlockQueue` |
| Connection cap, total and per IP | Tested | `TestLimits`: 1,000 total, 100 per IP by default; `GPS_MAX_PER_IP` configures the per-IP cap (carrier IP) |
| Cap on unknown IMEIs | Tested | `TestLimits`: at most 100 new `security.unknown_imei` rows per IP and hour, with IMEI, IP, time and counter only |
| Same IMEI in two places | **Pending** | H1-06; the alert, in the pilot |
| Authenticate the GPS (private APN or TLS) | **Requires third party** | Operator. Encryption needs prior authorisation (tender, art. 10) |
| The GPS waits for our ACK | **Requires hardware** | Parameter 1004 = 1 in every installation |

---

## 3. Sessions and accounts

| Control | Status | Test or task |
|---|---|---|
| The database stores the token's SHA-256, never the token | Tested | Permissions |
| 30 days of inactivity; revoking also cuts what is open | Tested | Permissions |
| Deactivating or removing someone cuts what is open | Tested | Permissions. Fixed on 24-12 |
| Second factor for `export` and `admin.*`, valid for 12 h; **always for support, including reads** (DL-42) | Tested in the database (`export`, `admin.*`); support rule **Pending** | Permissions; H1-04; the screen, in the pilot |
| Support requires a reason and only reads | Tested | Permissions |
| Password with Argon2id, 19 MiB, 2 passes ([OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)) | **Pending** | H1-12 |
| Attempt limit and uniform response | **Pending** | H1-12 |
| Cookie `__Host-`, `Secure`, `HttpOnly`, and `Origin` check | **Tested** | `TestSession` (H1-12) |
| Closed list of actions | **Pending** | H1-04 |
| Record rejected accesses in the log | **Pending** | H1-12. Today rejection rolls back the transaction and no row is left |
| Absolute session cap: 90 days from sign-in (30 days without use kept) | **Pending** | H1-04 (DL-42) |
| Second factor always for support, including reads (12 h) | **Pending** | H1-04 (DL-42) |
| `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; connect-src 'self'; worker-src 'self' blob:; base-uri 'none'; frame-ancestors 'none'; object-src 'none'` (no `unsafe-inline`/`unsafe-eval`; `blob:` added for the MapLibre worker and canvas in H1-19) | **Tested** | `TestWeb` (H1-17, H1-19) |
| Map data served by `gps api` from the same origin: only `map/algeria.pmtiles` under `/map/`, Range requests, 404 otherwise; the web style references no other host | **Tested** | `TestWeb` map subtests, `pnpm run e2e -- map` (H1-19) |

---

## 4. Isolation between companies

| Control | Status | Test or task |
|---|---|---|
| Without an open request, 0 rows | Tested | Permissions |
| Each table × read, insert, update and delete against another company | Tested | Permissions, automatic matrix |
| **Partitions:** no permission, and with their own RLS in case someone grants it by mistake | Tested | Permissions. Fixed on 24-12 |
| Seeing downwards does not allow writing downwards | Tested | Permissions |
| Permission per asset and data kind; revoking is final | Tested | Permissions. Fixed on 24-12 |
| A reading (`asset.history`) cannot write | Tested | Permissions. Fixed on 24-12 |
| New functions closed to everyone | Tested | Permissions. Fixed on 24-12 |
| Log that nobody modifies, not even the owner of the tables | Tested | Permissions |
| Minimum PostgreSQL version (17.12 or 18.7) | Tested | The schema refuses to install on an earlier one: checked with 18.6 |
| `app_api` only enters its own database | **Pending** | H1-04. Today it can connect to the `postgres` database |
| Isolation over HTTP | **Pending** | H1-15 |
| A permission does not show measurements before its `valid_from`, by measurement time | **Pending** | H1-04 (DL-42). Today it does show them |
| Rules, rule state, incidents and notices: another company 0 rows on read and 0 on write; the API cannot insert state, incidents or notices; acknowledgement only records who and when | Tested | Permissions (H1-10) |
| `gps rules` runs as `app_ingest`: it reads rules and telemetry and writes state, incidents and notices in one transaction per (rule, sensor), and cannot create or update rules | Tested | H1-11 |

**Every route is attacked (H1-15):** `TestAttacks` walks every registered route from the API's single route list: a company-B session gets the same 404 body and status for a company-A id as for a nonexistent id, revoked, expired, disabled-user and removed-membership sessions get 401 on the next request on every authenticated route, and 200 concurrent requests from two companies under `-race` return only the caller's own data. A route added without a case in the test fails the suite.

**History and alerts (H1-14):** `asset.history` logs the asset and interval and is limited to 24 h per request; `alert.read` only opens `notice`/`incident` for its own organization through `security.alert_org()` (never assets or telemetry); acknowledging an alert needs the `write` action (admin/operator), refuses readers with 403, and saves who (`security.session_user`) and when without closing the incident; unknown and other-company ids give the same 404; client `org_id` is rejected 400 before any database work.

**Sign-in (H1-12):** passwords are Argon2id (19 MiB, 2 passes, 1 thread, random salt) via `golang.org/x/crypto`; the API reaches accounts and sessions only through four `security definer` functions granted to `app_api` (`login_account` by exact email, `open_session` for active members only, `session_orgs`, `close_session`), never by table grants; unknown email and wrong password answer the same body and do the same hashing work; cookies are `__Host-` with `HttpOnly`, `Secure`, `SameSite=Lax`, and the token is stored only as its SHA-256; `POST` and `DELETE` require `Origin` = `GPS_ORIGIN`; 5 failures in 15 minutes slow the account and 20 the IP (`Retry-After`); behind a local reverse proxy the last `X-Forwarded-For` address counts as the client, never a header from a remote peer; `gps user create` reads the password from stdin and never logs it.

**Live assets (H1-13):** `GET /api/v1/assets` opens one transaction per request with `security.open_request` (or `security.continue_request` for a `cursor`), and every read runs inside it with `app.request` set; the organization always comes from the session (`security.session_org`), chosen at sign-in via `security.open_session` (single-organization accounts may omit `org_id`; multiple organizations must choose; unknown membership is rejected with no session row). A client-supplied `org_id` in the query, JSON body or any `Organization`/`X-Org-Id`/`X-Organization-Id` header is rejected with 400 before any database work. Without position permission the response has `position: null` and `position_why: "no_permission"`, never coordinates; shared assets are visible only through an active sensor or position grant (`asset_permission`).

**Web app (H1-17):** `gps api` serves the built `contracts/web/dist` at `/` and unknown non-API GET paths with the CSP above; hashed `/assets/*` are served with their content type and `Cache-Control: public, max-age=31536000, immutable`, a missing asset returns 404 and `/api/v1/*` is untouched. The built `index.html` has no inline `<script>`, no inline `<style>` and no `style=` attribute. Static files come from a runtime directory found from the working directory or executable (`web/dist` or `contracts/web/dist`), without a new required environment variable, so a clean checkout builds and tests Go without running pnpm. Freshness in the browser uses `server_now` plus a monotonic clock, never the phone clock, and keeps advancing offline from the last fetched response.

**The tests bite:** `mutants.sh` breaks 80 things on purpose and all 80 are detected.

**What RLS does not cover:** a superuser, foreign key checks and any cache added in front. If there is ever a cache, its key carries organization, user and permission.

---

## 5. Secrets

| Rule | Status |
|---|---|
| No secret in the repository. Only [.env.example](../.env.example), with no values | Reviewed in this delivery. Rule in `.gitignore` |
| The `app_*` roles are created without a password | Tested (H1-03): `gps migrate` creates them once, without a password; no SQL file carries a password, and PostgreSQL rejects their network login until one is set |
| `app_tasks` only creates partitions and retires raw data | Tested (H1-08): executes `security.ensure_partitions` and `security.retire_raw` (both `security definer`, owned by `app_owner`); reading telemetry, sessions or the log is denied |
| A DSN or token does not appear in logs or errors | **Pending**: H1-02 |
| Different passwords per role and per installation | **Pending**: deployment (each role's DSN carries its own password; no SQL contains one) |
| Backup keys stored outside the two servers | **Pending**: pilot |
| PostgreSQL superuser: only for installing | Rule. No automatic control |

`test.sh` uses a disposable database **without a password**, only on `127.0.0.1`. The development database of `mise run db` (`.gps-pg/`, port 5440) is the same. Never copy that configuration to a server.

---

## 6. Dependencies and backups

| Control | Status | Test or task |
|---|---|---|
| Exact version, lockfile and hash | Tested in pnpm and Go | `verify.py`: 107 packages in `supply/lock` and `web`, 2 in `ui`, 19 in Go. Python: PEP 723 and `UV_EXCLUDE_NEWER`; no hashes yet |
| 7-day wait, no scripts, official registry only | Tested | `verify.py`, `pnpm-workspace.yaml` and `UV_EXCLUDE_NEWER` in `mise.toml` |
| Known vulnerabilities | Tested: 0 | `govulncheck` 1.11.0 and `pnpm audit` |
| Go with patches | Tested | `toolchain go1.27.5` in `go.mod`. Without that line, an old Go downloaded 1.27.0, with 21 advisories |
| The core has no dependencies | Tested | `TestCoreUsesOnlyStandardLibrary` |
| Continuous copy to the second server, alarm after 60 s | **Pending** | Pilot |
| Separate daily encrypted backup | **Pending** | Pilot |
| **Restore rehearsed every month** | **Pending** | Pilot. A backup not restored does not count as a backup |

**Repeat every week:** `govulncheck`, `pnpm audit` and [PostgreSQL advisories](https://www.postgresql.org/support/security/).

---

## 7. Personal data and obligations in Algeria

Read in the official text on 24-12-2026. **This is not legal advice:** an Algerian professional must confirm it.

| Obligation | Source | Effect on the system | Status |
|---|---|---|---|
| Platform hosted in Algeria; no video or microphone | [Tender](https://www.arpce.dz/fr/file/b8e6g3), art. 20 | DL-16 and DL-18 | Decided |
| Encryption with prior authorisation | Tender, art. 10 | GPS and web TLS | **Requires third party** |
| Identify the customer **before** giving service | Tender, art. 22; [ARPCE 03/2026](https://www.arpce.dz/en/file/a4j7c7), art. 3–8 | Signed contract, document, NIN and power of attorney of the representative. **Separate database per service** | **Pending**, pilot |
| Access log kept for 1 year | Tender, art. 23 | `security.access_log` | Tested; deleting when the period ends, **pending** |
| Customer, vehicle and equipment records for ARPCE | Tender, art. 29 | Export | **Pending**, sellable |
| Log including **queries**, with reason and recipient | [Law 25-11](https://www.joradp.dz/FTP/JO-FRANCAIS/2025/F2025048.pdf), art. 41 bis 3 | Who, what, when and from where: yes. **Reason:** today only support's | Partial. I did not find the regulation |
| Record of processing activities and data officer | Law 25-11, art. 41 bis and 41 bis 2 | Document and person | **Requires decision** |
| Report a breach within 5 days | Law 25-11, art. 45 bis 8 | Written procedure | **Pending**, pilot |
| Taking data out of the country only with authorisation | [Law 18-07](https://www.joradp.dz/FTP/JO-FRANCAIS/2018/F2018034.pdf), art. 44 | No foreign service receives data: not maps, email or errors | Decided |
| Continuous temperature; documents kept 5 years (wholesale pharmacy) | [Arrêté 30-9-2025](https://joradp.dz/FTP/jo-francais/2026/F2026018.pdf), art. 13 and 29 | Retention per organization | Decided |

**Personal data the system will process:** the user's name and email, their IP, and the position of a vehicle, which may identify its driver.

**Tests and examples contain only invented data** or public examples from Teltonika's documentation. Real identifiers do not enter the repository or screenshots.

---

## 8. Before opening a port to the internet

- [ ] H1-03, H1-04, H1-12 and H1-15 closed
- [ ] The database only listens locally or on the private network, with a password
- [ ] `pg_hba.conf` uses `scram-sha-256` for every network connection, no `trust`
- [ ] Backup and restore rehearsed
- [ ] Encryption authorisation resolved
- [ ] Support second factor decided
- [ ] Breach procedure written
