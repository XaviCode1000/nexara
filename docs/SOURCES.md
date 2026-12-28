# Sources

Opened and read on **24 December 2026** with Obscura 0.2.9, unless stated otherwise.

**Rules:** open the document, do not cite a search engine. The official source replaces the blog. Anything that expires is reviewed before each phase.

---

## Teltonika

| Source | Used for |
|---|---|
| [Data sending protocol](https://wiki.teltonika-gps.com/view/Teltonika_Data_Sending_Protocols) | IMEI, frame, CRC, ACK. Maximum packet: 1,280 B |
| [FMC130 parameter list](https://wiki.teltonika-gps.com/view/FMC130_Parameter_list) and [FMB120 parameter list](https://wiki.teltonika-gps.com/view/FMB120_Parameter_list) | Factory values: 1000 = 300 s, 1001 = 30 s, 1002 = newest first, 1003 = no ping, 1004 = AVL ACK |
| [FMC130 GPRS settings](https://wiki.teltonika-gps.com/view/FMC130_GPRS_settings) | The ping is a `0xFF` byte. Backup server and *Duplicate* |
| [FMC130 AVL IDs](https://wiki.teltonika-gps.com/view/FMC130_Teltonika_Data_Sending_Parameters_ID) | 10800–10803 temperature, 10804–10807 humidity, 10808 magnet, 10820 battery |
| [EYE BTSMP1](https://wiki.teltonika-gps.com/view/EYE_SENSOR_/_BTSMP1) · [FAQ](https://wiki.teltonika-gps.com/view/EYE_FAQ) | Errors 25000 and 25001, minimum firmware, range, 4 sensors in MAC mode |
| [EYE firmware errata](https://wiki.teltonika-gps.com/view/BTS_firmware_errata) | A bug that can leave the sensor unable to announce itself |
| [Traccar 6.18.1, frame reading](https://raw.githubusercontent.com/traccar/traccar/v6.18.1/src/main/java/org/traccar/protocol/TeltonikaFrameDecoder.java) | Confirms that `0xFF` arrives standalone between frames |

The wiki shows no revision date. It has errata: it is cross-checked with captures.

## PostgreSQL

| Source | Used for |
|---|---|
| [Security](https://www.postgresql.org/support/security/) · [CVE-2026-120154](https://www.postgresql.org/support/security/CVE-2026-120154/) · [CVE-2026-14666](https://www.postgresql.org/support/security/CVE-2026-14666/) | Minimum versions: 17.12 and 18.7 |
| [Versions](https://www.postgresql.org/support/versioning/) | 18 ends on 14-11-2030. 19 was released on 19-11-2026 |
| [RLS](https://www.postgresql.org/docs/18/ddl-rowsecurity.html) · [rules and privileges](https://www.postgresql.org/docs/18/rules-privileges.html) | What it covers and what it does not; indexes and `LEAKPROOF` |
| [CREATE FUNCTION](https://www.postgresql.org/docs/18/sql-createfunction.html) · [default privileges](https://www.postgresql.org/docs/18/sql-alterdefaultprivileges.html) | Anyone can execute a new function |
| [Partitions](https://www.postgresql.org/docs/18/ddl-partitioning.html) | Creation and retirement by month |
| [Replication](https://www.postgresql.org/docs/18/warm-standby.html) · [continuous archiving](https://www.postgresql.org/docs/18/continuous-archiving.html) | Asynchronous replication can lose the last confirmed data |
| [mise](https://mise.jdx.dev) · [PostgreSQL on conda-forge](https://anaconda.org/conda-forge/postgresql) | Stack and development environment (DL-39); PostgreSQL is installed by mise |
| [Queues in Postgres, Brandur](https://brandur.org/postgres-queues) 🟡 blog | Long transactions and queues |

## Languages and packages

| Source | Used for |
|---|---|
| [Go, releases](https://go.dev/doc/devel/release) · [installation](https://go.dev/doc/install) · [toolchain](https://go.dev/doc/toolchain) | 1.27.5 current. Advisory source: [vuln.go.dev](https://vuln.go.dev) and [OSV](https://api.osv.dev/v1/query) |
| [Node, schedule](https://nodejs.org/en/about/previous-releases) · [versions](https://nodejs.org/dist/index.json) | 24 entered maintenance on 20-10-2026 (until 30-4-2028). 26 "Lithium" is the active LTS until 30-4-2029 |
| [pgx, changes](https://raw.githubusercontent.com/jackc/pgx/master/CHANGELOG.md) | 5.13.0 is the latest |
| Advisories for [React](https://github.com/facebook/react/security/advisories), [Vite](https://github.com/vitejs/vite/security/advisories), [TanStack Router](https://github.com/TanStack/router/security/advisories) and [MapLibre](https://github.com/maplibre/maplibre-gl-js/security/advisories) | None affects the locked versions (`pnpm audit`: 0) |
| [pnpm, supply-chain security](https://pnpm.io/supply-chain-security) · [settings](https://pnpm.io/settings) · [lockfile format](https://pnpm.io/lockfile-format) | Package manager and supply gate (DL-40) |
| [uv, installation](https://docs.astral.sh/uv/getting-started/installation/) | Stack via mise (DL-39) |

## Security

| Source | Used for |
|---|---|
| [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html) | 30 days in total with one factor; 24 h with two |
| [OWASP ASVS 5.0, sessions](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/en/0x16-V7-Session-Management.md) | Absolute cap; close everything on deactivation |
| OWASP: [passwords](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html) · [sessions](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html) · [multi-tenant](https://cheatsheetseries.owasp.org/cheatsheets/Multi_Tenant_Security_Cheat_Sheet.html) · [logging](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html) | Argon2id, cookies, per-transaction context |

## Algeria, official text

| Text | Used for |
|---|---|
| [Geolocation tender](https://www.arpce.dz/fr/file/b8e6g3), 2022, annex D | Hosting, encryption, log, identity, records |
| [ARPCE file](https://www.arpce.dz/fr/service/gps) | Authorisation documents. It asks for the architecture and the equipment brands |
| [ARPCE, decision 03/2026](https://www.arpce.dz/en/file/a4j7c7), 22-1-2026 | Subscriber identification |
| [ARPCE, decision 06/2026](https://www.arpce.dz/fr/file/a3y6u1) | Only the header was read: mobile telephony and satellite. Not our case |
| [Law 25-11](https://www.joradp.dz/FTP/JO-FRANCAIS/2025/F2025048.pdf) and [Law 18-07](https://www.joradp.dz/FTP/JO-FRANCAIS/2018/F2018034.pdf) | Personal data |
| [Arrêté of 30-9-2025](https://joradp.dz/FTP/jo-francais/2026/F2026018.pdf) | Temperature in pharmaceutical distribution |

## Development simulator, tier 2 (DL-45, 2026-12-27)

Researched 2026-12-27; full comparison (35 rows: protocol, realism, license, maturity, risks) in [`evidencias/2026-12-27/gps-simulator-tools.csv`](../evidencias/2026-12-27/gps-simulator-tools.csv). All of these are development-only (DL-45) and stay out of the product path (CC-1).

| Source | Used for |
|---|---|
| [mb_gps_emulator](https://github.com/ffbmarcinbrodowski/mb_gps_emulator) @ `8071931381d9e60f9bf8870adf2fd16d28705a8a` (MIT, 2026-10-22, test suite run green 2026-12-27) | Tier-2 Teltonika emulator: Codec 8/8E TCP, GraphHopper routes, Teltonika acquisition policy, offline buffer. Fork locally; its encoder was cross-checked against `contracts/json/teltonika_codec8e.py`. Nexara changes are kept as a versioned patch, `tools/devsim/patches/mb-eye-fmc.patch` (EYE thermal R02 + FMC130 fidelity R34), reapplied by `tools/devsim/setup.sh` |
| [GraphHopper 11.1](https://github.com/graphhopper/graphhopper/releases/tag/11.1) (`graphhopper-web-11.1.jar`, Apache-2.0) + [config-example](https://raw.githubusercontent.com/graphhopper/graphhopper/11.x/config-example.yml) | Self-hosted routing for the emulator instead of the rate-limited public API |
| [Geofabrik: Algeria extract](https://download.geofabrik.de/africa/algeria.html) (`algeria-latest.osm.pbf`, ~285 MB, ODbL) | Road network for GraphHopper. Attribution required if routes are shown in a demo |
| [Toxiproxy](https://github.com/Shopify/toxiproxy) `v2.13.0` (MIT) | Mobile-network impairment (latency/jitter/loss/outage) between emulator and ingestion |
| [FMC130 sleep modes](https://wiki.teltonika-gps.com/view/FMC130_Sleep_modes) · [Trip/Odometer](https://wiki.teltonika-gps.com/view/FMC130_Trip/Odometer_settings) | Fidelity checklist (R34 in the research CSV): record triggers (300 s/10°/100 m/Δ10 km/h), stop rule, send vs record periods, sleep modes and their disabled IOs |
| [dnoe/gpslint](https://github.com/dnoe/gpslint) `v0.3.9` (MIT, 0-dependency Go CLI) | Phase 4 capture QA (R13): per-packet frame/CRC-16/IBM/IMEI-Luhn checks and CRC-preserving redaction before any capture reaches `evidencias/`. Pinned release binary, SHA-256 verified against the same-release `checksums.txt` by `tools/devsim/setup.sh` (transport integrity, not provenance). Single maintainer, young project: a development aid only (DL-45), never a merge gate |
| Eclipse SUMO `1.29.0` via [PyPI `eclipse-sumo==1.29.0.1`](https://pypi.org/project/eclipse-sumo/) (EPL-2.0) | Phase 4 optional traffic scenarios (R06): offline deterministic simulation exported as FCD and converted to Codec 8E by `tools/devsim/fcd_to_codec8e.py`. Installed by `tools/devsim/setup-sumo.sh` into the git-ignored devsim venv |

## Route optimization — cuOpt, Colab CLI and CPU baseline (2026-12-28)

Researched 2026-12-28; full analysis and decision in [CUOPT_COLAB.md](CUOPT_COLAB.md) (DL-49). Versions move fast (cuOpt `main` is the unreleased 26.12; the Colab CLI is 0.x): re-check the exact tag and release date before any spike.

| Source | Used for |
|---|---|
| [NVIDIA cuOpt `v26.10.01`](https://github.com/NVIDIA/cuopt/tree/v26.10.01) (Apache-2.0, latest stable release 12-11-2026; `main` is 26.12 dev): README, `docs/cuopt/source/system-requirements.rst`, `routing-features.rst`, `python/cuopt/cuopt/routing/vehicle_routing.py` and `validation.py` at the tag | Routing API surface (capacity dimensions, breaks, order–vehicle matching), system minima (16 GB RAM, 100 GB disk, Volta+), time-limited heuristic with no seed in Python `SolverSettings`, install channels, self-hosted server form |
| [PyPI `cuopt-cu12` / `cuopt-cu13` 26.10.1](https://pypi.org/project/cuopt-cu13/) (12-11-2026) | The wheels are the `cu12`/`cu13` pair — there is no `cuopt` project on PyPI (404). License expression Apache-2.0; RAPIDS closure pinned `26.10.*` |
| [cuopt-examples: `last_mile_delivery/cvrp_daily_deliveries.ipynb`](https://github.com/NVIDIA/cuopt-examples/blob/main/last_mile_delivery/cvrp_daily_deliveries.ipynb) + `colab_setup/` + `routing_optimization_over_server/` (Apache-2.0) | Instance reused by the CPU baseline (8 locations, demands `[0,4,4,2,2,1,2,1]`, capacities `[8,8,4]`); Colab install cell (choose `cu12`/`cu13` by CUDA version, uninstall conflicting cuda packages); self-hosted server notebooks |
| [google-colab-cli](https://github.com/googlecolab/google-colab-cli) README + `docs/05_run_command.md` (Apache-2.0); [PyPI `google-colab-cli` 0.8.1](https://pypi.org/project/google-colab-cli/) (05-12-2026, `requires-python >=3.12`) | Official CLI, repository created 2026-04-17. `colab run` fresh-VM lifecycle and teardown, 30 s idle timeout by default, OAuth2/ADC authentication, compute-unit entitlements; breaking timeout changes recorded in its own design-doc logs, Sep–Dec 2026 |
| [NVIDIA cuOpt docs at `v26.10.01`: introduction, convex-features, milp-features](https://github.com/NVIDIA/cuopt/tree/v26.10.01/docs/cuopt/source) | Full non-routing surface (§3.5 of [CUOPT_COLAB.md](CUOPT_COLAB.md)): LP methods PDLP/barrier/dual-simplex with duals and reduced costs in examples; QP quadratic objectives via barrier at this tag; QCQP/SOCP beta (CVXPY only among modeling languages); MIP beta (GPU primal heuristics + CPU branch-and-bound, incumbent/logging callbacks, modeling languages AMPL/GAMS/PuLP/Pyomo/JuMP/CVXPY) |
| [cuOpt routing depth at `v26.10.01`](https://github.com/NVIDIA/cuopt/blob/v26.10.01/python/cuopt/cuopt/routing/vehicle_routing.py) (`vehicle_routing.py`, `distance_engine.WaypointMatrix`, `re_routing.py`) + `routing-features.rst` | Heterogeneous fleet matrices/waypoint graphs, start≠end depots, fixed/max costs, distance-based breaks, prizes, pickup-and-delivery, initial solutions, `BatchSolve`; re-routing helper assumptions (fleet unchanged, current stop finished, PDP only, one capacity dimension) |
| [cuOpt server & gRPC docs at `v26.10.01`](https://github.com/NVIDIA/cuopt/tree/v26.10.01/docs/cuopt/source/cuopt-server) | Self-hosted REST/gRPC service, remote execution by `CUOPT_REMOTE_HOST/PORT` from Python/C/CLI clients, async LP/MIP/QP clients (submit/wait/cancel, stream logs/incumbents), routing job API; container notes require caller-built security layers |
| [cuopt-examples beyond last-mile](https://github.com/NVIDIA/cuopt-examples) (`workforce_optimization`, `car_rental_optimization`, `supplier_selection`, `intra-factory_transport`, `AI-accelerated-routing`, `cuopt-agent`) | Service-pattern evidence for §7.2: MILP shift assignment with Pareto cost/coverage/fairness; MILP fleet sizing and transfers; QP concentration risk `wᵀCw` with duals; AMR pickup-and-delivery over CSR waypoints; EARLI RL-initialized cuOpt populations; NeMo/LangChain agent with mandatory ambiguity handling |
| [NVIDIA cuOpt skills](https://github.com/NVIDIA/cuopt/tree/main/skills) (`cuopt`, `cuopt-developer`, `cuopt-mip-algorithm-discovery`, `cuopt-multi-objective-exploration`) | Agent-facing gotchas and workflows on the unreleased 26.12 line (re-read at the pinned tag before any spike), including the Pareto-frontier discipline reused in §7.2: payoff table, normalization, weighted-sum hull limits, ε-constraint sweeps |
| [OR-Tools 9.15.6755 on PyPI](https://pypi.org/project/ortools/) (14-01-2026, Apache-2.0) + [baseline evidence](../evidencias/2026-12-28/cpu_vrp_baseline.log) | CPU adapter candidate: matched brute-force optima (26.2 plain CVRP; 28.9 compatibility variant) in both runs on 2 CPU cores with no GPU, installed ephemerally via `uv` with an exact pin |

## Not found or not opened

| What | Effect |
|---|---|
| ANPDP website (data authority) | Not responding |
| Access log regulation (Law 25-11, art. 41 bis 3) | Not located. The log may need more fields |
| Current text on equipment homologation | I searched the [Journal officiel no. 10 of 2026](https://www.joradp.dz/FTP/JO-FRANCAIS/2026/F2026010.pdf) and it is not there. Ask ARPCE |
| Pharmaceutical guide of 2026 | The ministry does not respond |
