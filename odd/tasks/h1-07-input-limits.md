# h1-07-input-limits

Feature: Milestone 1 · H1-07 "Input limits" · Scope: `contracts/go/**`, `contracts/sql/**`, `docs/**`, `odd/tasks/**` · Date: 2026-12-28 · Branch: `feat/h1-07-input-limits`

## Specs

- **S1** — User: "encargate de organizar la implemetacion lo que queda pendiente de Milestone 1 — pendiente (en orden de dependencias) en pr's separadas y bien organizadas"
- **S2** — `docs/BACKLOG.md:123` H1-07 **Do:** "cap on total connections and per IP, and a cap on unknown IMEIs."
- **S3** — `docs/BACKLOG.md:125` H1-07 Acceptance: "5,000 silent connections from one IP do not stop a good GPS from connecting and receiving its ACK."
- **S4** — `docs/BACKLOG.md:126` H1-07 Acceptance: "2,000 invented IMEIs create no more than 100 rows per IP and hour."
- **S5** — `docs/BACKLOG.md:127` H1-07 Acceptance: "The per-IP cap is configurable: several GPS devices may go out through the same carrier IP."
- **S6** — `docs/BACKLOG.md:129` H1-07 check: `cd go && go test -run TestLimits ./cmd/gps`
- **S7** — `docs/DECISIONS.md` CC-8: "15 digits, unknown | **`00`** and close | Only the attempt: IMEI, IP, time and counter. **No telemetry**"
- **S8** — `AGENTS.md` What may be touched: "`contracts/go/*.go` (core) | Standard library only. No database, network or private clock: time enters through `Clock`"; "`contracts/sql` | The schema changes only through a new migration. An already applied migration **must not be edited**".
- **S9** — `AGENTS.md` A task is done when: "Its check and `mise run test-all` pass." · "The new test **fails** if the change is removed. If it protects something important, add its breakage to `mutants.sh` and raise the count in `test.sh`." · "The documentation matches the code."
- **S10** — `AGENTS.md` Forbidden: "Weakening, skipping or deleting a test to make it pass." · "Making a quality check pass by raising a limit, adding an exclusion or a suppression comment". DL-43 thresholds: file size 500 lines, `funlen` 80/50, `gocognit` 20, `nestif` 5.
- **S11** — `AGENTS.md` Language: "The entire project must be in English: documentation, comments, tests, names, configuration and messages."

## Tasks

- **T1** (S2-S6, S9) — RED: `contracts/go/cmd/gps` `TestLimits` covering every acceptance line (5,000 silent connections from one IP do not block a good GPS from connecting and receiving its ACK; 2,000 invented IMEIs create at most 100 `security.unknown_imei` rows per IP and hour; per-IP cap configurable) · commit pending
- **T2** (S2-S5, S7) — GREEN: connection caps (total and per IP, configurable per IP) and unknown-IMEI row cap per IP and hour, kept in production values without touching H1-06 behaviour · commit pending
- **T3** (S6, S8-S11) — docs that describe the option, `mutants.sh` breakages and count in `test.sh`, `mise run test`, `mise run test-all`, `mise run lint`, `mise run size` · commit pending

Route: `gentle-ai-worker` (context backstop fired: parent discovery budget exhausted). Surfaces allowed: `contracts/go/`, `contracts/sql/`, `contracts/quality/` may NOT be changed, `contracts/mutants.sh`, `contracts/test.sh`, `docs/`, `odd/tasks/`.

## Log

- **L1** — User request verbatim:

````text
encargate de organizar la implemetacion lo que queda pendiente de Milestone 1 — pendiente (en orden de dependencias) en pr's separadas y bien organizadas
````

- **L2** — Exploration before delegation: `contracts/sql/migrations/0001_schema.sql:159` already has `security.unknown_imei (imei pk, attempts, first_seen, last_seen, ip inet)` granted to `app_ingest` at line 270; `contracts/go/cmd/gps/ingest.go` wires `contracts.Ingest` with DL-35 production values (`ingestMaxFrame` 1300, `ingestSaveFor` 5 s, `ingestIdle` 360 s, `ingestImeiTimeout` 10 s, `ingestDrain` 5 s); `device` table at line 152 (`security.device`, 15-digit IMEI). No migration is needed unless the worker finds the row-cap cannot be enforced with the existing table.
