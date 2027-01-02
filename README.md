# Nexara — GPS and temperature telemetry

Platform to see where vehicles are and at what temperature the cargo travels. Teltonika GPS and EYE sensors. First market: Algeria.

> **Status, 2026-12-30: Milestone 1, not sellable (`v0.1.0`, DL-41).**
> The whole chain runs with simulated GPS: reception, decoder, rules, database, API, web interface with asset list, card, history, alerts and map. Email notices and the physical GPS are still pending (pilot).

---

## 1. Install

The whole stack comes from [mise](https://mise.jdx.dev), the project's environment manager, and is pinned in `mise.toml` + `mise.lock`: Go 1.27.5, Node 26.15.1, pnpm 12.30.1, Python 3.14, uv 0.14.0, golangci-lint 2.16.0 and PostgreSQL 18.7 (conda-forge, prebuilt, with `btree_gist`). Tested on **Fedora 45, 64-bit**; on Debian 13 the suite also passed. On Windows use WSL2.

1. Install mise once: follow its [documentation](https://mise.jdx.dev/getting-started.html) (or `curl https://mise.run | sh`, your package manager or the release binary).
2. Inside the repository:

```bash
mise install        # downloads the versions pinned in mise.lock; needs internet the first time
mise ls --current   # no version should appear as (missing)
```

`mise.toml` exports the development environment variables: `PG_BIN`, `PG_DSN`, `PG_CTL` and `UV_EXCLUDE_NEWER=7 days` (Python scripts wait 7 days, like pnpm and Go). You do not need to configure PostgreSQL by hand or create `.env` for the suite.

| Program | Version | Purpose |
|---|---|---|
| PostgreSQL | **18.7** or later in the 18 line (17.12 also works) | Database, via conda with mise |
| Go | **1.27.5** | Server |
| Node | **26.15.1** (active LTS "Lithium") | Build and test the interface |
| pnpm | **12.30.1** | Install and test the interface |
| Python + uv | **3.14** + **0.14.0** | Python tests |
| golangci-lint | **2.16.0** | Go static quality gate |
| git, bash, gcc | System ones | `gcc` only for data races |

---

## 2. Run what exists

```bash
mise run lint        # static quality: Go lint, file size, suppressions (no database)
mise run test        # 1–2 minutes
mise run test-all    # 2–4 minutes: adds data races and 80 deliberate breakages
```

It must finish without any `FAIL` line. The last line of `test-all` is `80 of 80 detected`.

- It creates a disposable database on port 5544 and removes it when done. It does not touch other databases.
- **Never run two at once.**

mise tasks:

| Task | Purpose |
|---|---|
| `mise run test` | Before every commit |
| `mise run test-all` | Before closing a task |
| `mise run quick` | Core without database: `go vet` and `go test` |
| `mise run lint` | Static quality without database: Go lint, file size and suppression checks |
| `mise run size` | PR size budget by review category, before opening a PR (DL-44); CI reports it informationally |
| `mise run db` / `mise run db-stop` | Development database on port 5440 (`.gps-pg/`, ignored by git) |
| `mise run mockup` | Regenerates `mockup.html` from `mockup.src.html` |

`mise tasks ls` lists them all. The usual commands also work inside `mise exec --` (for example `mise exec -- bash -c 'cd contracts && ./test.sh'`).

**See the whole chain:** from `contracts`, `mise exec -- ./demo.sh` starts a disposable database, the `gps` processes (ingest, decode, rules, tasks, api) and the simulator with 10 GPS devices of 2 companies, checks the four points of [PRD "Done when"](docs/PRD.md#done-when), and leaves the time of each stage under `evidencias/`. It needs `curl` and takes well under a minute.

**View the mockup:** open [contracts/ui/mockup.html](contracts/ui/mockup.html) in the browser. The data is made up and the map is a drawing.

**Build the web app:** `cd contracts/web && pnpm install --frozen-lockfile && pnpm run build && pnpm test`. `gps api` serves the built files from `contracts/web/dist`; see [ARCHITECTURE](docs/ARCHITECTURE.md).

---

## 3. If something fails

| Message | Fix |
|---|---|
| `Missing PostgreSQL: set PG_BIN` | `mise install`; check `mise ls --current`. If it persists: `mise env --json` must show `PG_BIN` |
| `Missing go in PATH` (or `node`, `pnpm`, `uv`, `golangci-lint`, `python3`) | `mise install`, or run with `mise exec -- <command>` |
| `PostgreSQL … has RLS security bugs` | Use 18.7 or 17.12: `mise use conda:postgresql@18.7` and `mise lock -p linux-x64` |
| `FAIL package age and hash` | A package is younger than 7 days. Do not skip it: [rule](docs/TESTING.md#5-when-a-test-fails) |
| `address already in use` | Another suite is running, or run `mise run db-stop` if the development database was left running |

---

## 4. What to read

| I want… | Document |
|---|---|
| **To start programming** | [AGENTS.md](AGENTS.md) and then [docs/BACKLOG.md](docs/BACKLOG.md) |
| To know what is built | [docs/PRD.md](docs/PRD.md) |
| To simulate GPS devices without hardware | [docs/DEV_SIMULATOR.md](docs/DEV_SIMULATOR.md) |
| To understand how it works | [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) |
| To know why something was decided | [docs/DECISIONS.md](docs/DECISIONS.md) |
| To review security | [docs/SECURITY.md](docs/SECURITY.md) |
| To write or run tests | [docs/TESTING.md](docs/TESTING.md) |
| To see what was actually tested | [docs/VERIFICATION.md](docs/VERIFICATION.md) |
| **To decide what is missing** | [docs/QUESTIONS.md](docs/QUESTIONS.md) |
| To check the sources | [docs/SOURCES.md](docs/SOURCES.md) |

| Folder | Contents |
|---|---|
| [contracts/](contracts/README.md) | The code that governs the system, with its tests |
| `evidencias/` | Test outputs and screenshots |
