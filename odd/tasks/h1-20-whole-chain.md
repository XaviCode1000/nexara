# H1-20 · The whole chain

**Goal:** one command (`contracts/demo.sh`) brings up the database, the `gps` processes and
the simulator with 10 GPS devices and 2 companies, and proves the four points of
`docs/PRD.md#done-when`, leaving stage times under `evidencias/`; then tag `v0.1.0`.

**Owner:** session A (after H1-17, H1-18, H1-19 merged).

## Specs

### S1 · One command starts everything (PRD "Done when")

> A single command starts everything with 10 GPS devices and 2 companies and checks, without intervention:

### S2 · Criterion 1 — zero acknowledged data lost

> 1. Zero acknowledged data lost after stopping the database and after killing reception.

### S3 · Criterion 2 — two hours without network

> 2. Two hours without network: history is completed and current state does not go backwards.

### S4 · Criterion 3 — cold break one alert, door open none

> 3. A 30 min cold break produces **one** alert; a door open 3 min, **none**.

### S5 · Criterion 4 — company B gets "does not exist"

> 4. Company B receives "does not exist" when asking for anything from company A.

### S6 · Acceptance and evidence (BACKLOG H1-20)

> **Do:** `demo.sh` starts the database, processes and simulator, and checks the four points of ["Done when"](PRD.md#done-when).
> **Acceptance:** exits with 0 on a fresh clone. Repeated three times in a row without failures. The times of each stage are left in `evidencias/`. Closing this task triggers annotated tag `v0.1.0` on `main`, marked not sellable (DL-41).
> ```bash
> for i in 1 2 3; do ./demo.sh || break; done; echo "exit $?"
> ```

### S7 · Tag v0.1.0 (DL-41)

> **Annotated `vX.Y.Z` tags on `main`**. `v0.1.0` when `demo.sh` passes 3 times, `mise run test-all` passes and CI is green, all on the same commit; not sellable.

### S8 · User request (verbatim, Spanish)

> Para llegar al sistema funcionando end-to-end sin el GPS real queda una sola tarea:
> H1-20 · Toda la cadena (contracts/demo.sh): levantar DB, procesos gps (ingest, decode, rules, tasks, api) y simulador (10 GPS, 2 empresas), validar los 4 criterios de docs/PRD.md#done-when, correr 3 veces seguidas sin fallas, guardar tiempos en evidencias/ y cerrar con el tag anotado v0.1.0 (not sellable, DL-41).

## Tasks

| Task | Specs | Route | Commit |
|---|---|---|---|
| T1 · demo harness: DB, roles, migrations, seed 10 GPS / 2 companies, start gps processes and simulator | S1, S6 | inline | done |
| T2 · checks for the four criteria leaving per-stage times under evidencias/ | S2–S5 | inline | done |
| T3 · three consecutive runs, docs and counts, lint, test-all, size | S6 | inline | done |
| T4 · merge, annotated tag `v0.1.0` on main with not-sellable note, evidence | S7 | inline | pending |

## Log

- **L1** (user): Para llegar al sistema funcionando end-to-end sin el GPS real queda una sola tarea:
  H1-20 · Toda la cadena (contracts/demo.sh): levantar DB, procesos gps (ingest, decode, rules, tasks, api) y simulador (10 GPS, 2 empresas), validar los 4 criterios de docs/PRD.md#done-when, correr 3 veces seguidas sin fallas, guardar tiempos en evidencias/ y cerrar con el tag anotado v0.1.0 (not sellable, DL-41).

- **L2** (implementation, 2026-12-30): `contracts/demo.sh` builds `gps` and `simulator`, creates a disposable PostgreSQL and migrates it, seeds 2 companies, 10 devices (`356307042440001`–`010`), sensors, slots, installations and a cold-chain rule, starts `ingest`, `decode`, `rules`, `tasks` and `api`, and drives the simulator. New simulator `-start` (device time, RFC3339) and `-first` (1-based first device) flags make 2 h offline history and per-device scenarios possible without waiting; tests in `internal/simgps` and `cmd/simulator`. Checks: criterion 1 = 100 + 200 acknowledged = 300 saved (after DB stop and after `kill -9` of ingest); criterion 2 = 241 readings (1 current + 240 of 2 h) with `reading_state` at the newest; criterion 3 = 30 min cold break one `detected_later` alert, 3 min door none; criterion 4 = company B gets the same 404 as a nonexistent id for company A readings and acknowledge. Three consecutive runs passed in 28 s, 25 s and 25 s, stage times in `evidencias/2026-12-30/h1-20-demo-*.log`.
