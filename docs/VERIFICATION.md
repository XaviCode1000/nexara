# What has been checked

24 December 2026 · Full outputs: [evidencias/2026-12-24](../evidencias/2026-12-24/)

**Conclusion:** the technical base works on PostgreSQL 17.12 and 18.7, and with the clock up to January 2028. Everything is **with a simulated GPS**. There is no product to test yet.

**Labels.** **Tested:** run on this day. **Not reproduced:** measured earlier, not today. **Decided without testing**, **Requires hardware** and **Requires third party** are in [QUESTIONS.md](QUESTIONS.md#3-what-still-needs-testing).

**Machine:** Debian 13, 2 CPU, 2 GB. Go 1.27.5, Node 24.24.0, uv 0.14.0, Python 3.13, pgx 5.13.0, psycopg 3.3.2.

---

## 1. The suite

`./test.sh --todo`

| Code | PostgreSQL | Time zone | Permissions | Breakages | Exit |
|---|---|---|---|---|---|
| Received | 17.12 | Africa/Algiers | 52 of 52 | 20 of 20 | 0 |
| Received | 18.7 | UTC | 52 of 52 | 20 of 20 | 0 |
| **Fixed** | 17.12 | Africa/Algiers | **67 of 67** | **27 of 27** | **0** |
| **Fixed** | 18.7 | UTC | **67 of 67** | **27 of 27** | **0** |
| **This delivery**, in a clean environment | 18.7 | UTC | **67 of 67** | **27 of 27** | **0** |
| **This delivery** | 17.12 | Africa/Algiers | **67 of 67** | **27 of 27** | **0** |

**Clean environment:** empty home folder and no inherited variables. Only the README, `AGENTS.md`, H1-01 and [TESTING.md](TESTING.md) were followed: suite, new clone of the repository, development database and single tests. Everything came out at 0 ([log](../evidencias/2026-12-24/entorno_limpio.log)). **What was not tested:** the commands with `sudo`, due to lack of administrator permissions. PostgreSQL 18.7 was extracted from the official packages, and Go and Node went to a home folder. `git`, `gcc` and `curl` were already on the system.

**Re-verified on Fedora 45 (24-12-2026):** with the stack from `mise.toml` (Go 1.27.5, Node 26.15.1, pnpm 12.30.1, Python 3.14.11, uv 0.14.0, PostgreSQL 18.7 from conda-forge) and `mise run test-all`: 67 of 67 permissions, 27 of 27 breakages, exit 0 in 2m 25s ([log](../evidencias/2026-12-24/mise_probar_todo_pnpm_node26.log)). Before, with Node 24.24.0 and npm, the same command gave exit 0 in 2m 27s ([log](../evidencias/2026-12-24/mise_probar_todo.log)). The development database (`mise run db`) was also tested with `test_permissions.py` and `go test ./pg`.

**What CI now covers:** `ci.yml` runs the suite on PostgreSQL 18.7 for pushes and pull requests, and can be dispatched by hand. `nightly.yml` runs `mise run test-all` on both 18.7 and 17.12 (`fail-fast: false`) and uploads each run's log as an artifact kept 7 days. PostgreSQL 17.12 is a nightly variant, not a supported floor unless it stays green.

The received code passed **its own** tests and still had eight defects. They appeared through separately written attacks and by reading the official documentation. The first seven now have their test; the eighth is a fixed line in `go.mod`.

---

## 2. Checks outside the suite

| What | Command or file | Result |
|---|---|---|
| Clock on 1-1-2027, received code | [futuro.sh](../evidencias/2026-12-24/futuro.sh) `8` | **Fails:** "no ACK after 200 attempts". Permissions 52 of 52: the suite did not see it |
| Clock on 1-1-2027, 2-2-2027, 31-8-2027 and 28-1-2028, fixed code | `futuro.sh 8`, `40`, `250`, `400` | Permissions 67 of 67 and all Go tests, all four times. Repeated with this delivery at `8` and `400` ([log](../evidencias/2026-12-24/entrega_final_futuro.log)) |
| Isolation attacks, 17.12 and 18.7 | [ataque.py](../evidencias/2026-12-24/ataque.py) | Six got in on the received code. None on the fixed code |
| PostgreSQL 18.6, too old | `psql -f sql/migrations/0001_schema.sql` | Rejected, with its message |
| Random inputs to the decoder | `go test -fuzz FuzzDecode -fuzztime 90s` | 1,942,746, 0 crashes |
| Go vulnerabilities | `govulncheck` 1.11.0 | 0 |
| Package vulnerabilities | `pnpm audit` in `ui` and `supply/lock` | 0 |
| Texts with Node 24 and 26 | `verify_texts.mjs` | 583 of 583 |
| Mockup, 36 screens | `capture.mjs`, with Obscura | 295 of 295. **It is not a real browser** |
| Arabic text without isolation | `bidi.mjs` | 7 of 8 are reordered; isolated, none |

**Measurements** (several runs; they vary by machine)

| Measurement | Result |
|---|---|
| Storing raw | 28,994–31,687 records/s |
| Decoding with one, two and four processes | about 1,700–1,800, 3,100–3,400 and 3,600–3,800 records/s |
| Reading 1,000 readings, without control → with permissions and log | 1.56 → 3.56 ms (17.12); 1.54 → 2.53 and 1.81 → 3.15 ms (18.7) |
| 5,000 silent connections from one IP | All accepted, about 7 KB each |
| 2,000 invented IMEIs | 2,000 rows in 1.09 s |

---

## 3. Defects found and fixed

| # | Defect | Effect | Now |
|---|---|---|---|
| 1 | **Partitions hand-written up to December 2026** | Reception stopped on 1-1-2027 | `security.ensure_partitions`, called daily by `gps tasks` as `app_tasks` (H1-08) |
| 2 | **The maintenance byte `0xFF` broke the next frame** | Connection cut and data not stored, on every ping | Ignored, with a cap |
| 3 | An operator without a second factor could undo a revocation | Another company got access back | Revoking is final |
| 4 | Deactivating or removing someone did not cut what they had open | They kept seeing the map for up to 5 min | Cut immediately |
| 5 | A read-only request could write | The log said one thing and another happened | Only `write` and `admin.*` write |
| 6 | Any new function was left open to the API | An oversight would have exposed data | They are born closed |
| 7 | Partitions had no RLS of their own | A `GRANT` by mistake let 4,000 rows from 4 companies be read | RLS on each one |
| 8 | `go.mod` did not pin the Go patch | An old Go downloaded 1.27.0, with 21 advisories | `toolchain go1.27.5` |
| 9 | **`app_*` roles created unconditionally and with no password policy** | A second database on the server could not be migrated; passwords had no owner | `gps migrate` creates the roles only if missing, without passwords; no SQL file carries a password |

Also: the tests used fixed dates and expired; `test.sh` did not say why `initdb` failed; the schema did not require a minimum PostgreSQL version.

---

## 4. Known defects, not fixed

They are part of Milestone 1. **None blocks starting.**

| Defect | Task |
|---|---|
| The action of `security.open_request` is free text | H1-04 |
| `app_api` can connect to the `postgres` database | H1-04 |
| Missing partition treated as an "impossible value" when decoding | H1-04 |
| The position is truncated instead of rounded | H1-04 |
| Production time limits are nowhere; the test ones would cut off a healthy GPS | H1-06 |
| The ping does not renew the connection's time limit | H1-06 |
| No cap on connections or unknown IMEIs | H1-07 |
| Someone who knows an IMEI can store false positions | Pilot, with the operator |
| Rejected accesses do not go into the log | H1-12 |
| An inter-company permission also shows what is before its start | [P-6](QUESTIONS.md) |
| Codec 8 is stored and confirmed, but not decoded. Its month of raw data is not deleted | Pilot |
| The mockup fixes Algiers' time zone instead of using the server's | H1-17 |

---

## 5. Not reproduced today

| Earlier claim | Where |
|---|---|
| Traccar 6.18.1 confirmed records it did not store | [resultados_pruebas.md](../evidencias/2026-12-23/resultados_pruebas.md) |
| Storing and confirming: p99 0.62 ms | Same |
| TimescaleDB 2.32.3 rejects its compression with RLS | Earlier sources |
| Map sizes, prices and review analysis | Market |

The effect of a long transaction on the queue was measured today and **is not conclusive**.

---

## 6. Contradictions fixed between documents

| It said | It says now |
|---|---|
| Without a partition, "the packet is set aside and the queue continues" | There is no ACK: reception stops |
| 52 permissions tests and 20 breakages | 67 and 27 |
| Production with PostgreSQL 18, tested only on 17 | Tested on both |
| Node 20 or higher | Node 26 (active LTS). 20 has been unsupported since April |
| Storage time limit of 5 s; tests, 2 s | 5 s in production; 2 s only in tests |
| Two decoders: 4,070–4,500 records/s | 3,105–3,365 |
| "CI generates a matrix" | `ci.yml` runs the suite on PostgreSQL 18.7; `nightly.yml` runs `test-all` on 18.7 and 17.12 |
| The JSON contract, inside a document | In [dedicated files](../contracts/json/) |
