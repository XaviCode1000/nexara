# cuOpt and the Colab CLI — research and decision

28 December 2026 · Decision proposal: DL-49 in [DECISIONS.md](DECISIONS.md) · Sources: [SOURCES.md](SOURCES.md) · CPU baseline evidence: [`evidencias/2026-12-28/cpu_vrp_baseline.log`](../evidencias/2026-12-28/cpu_vrp_baseline.log)

**Verdict in one sentence:** adopting NVIDIA cuOpt through the Google Colab CLI today would make Nexara's software *worse* — it cannot run in the gate, breaks hosting and scope decisions already taken, and optimizes an orders problem Nexara does not have yet; what is worth keeping is the architecture pattern (port + adapter + independent validator + benchmark outside the gate), not either tool.

---

## 1. The question

The owner asked whether NVIDIA cuOpt, driven from a local back-end through the official Google Colab CLI, would help develop this application faster and at higher quality — in particular for planning routes of refrigerated vehicles whose cargo, compartments and delivery windows differ.

This document checks that claim against (a) the primary sources of both tools, read on 28 December 2026, (b) the rules already in force in this repository, and (c) a CPU baseline measured on a machine with no GPU. Statuses: **[P]** measured here, **[D]** documented by the vendor at the cited version, **[I]** inference from [D] facts.

## 2. What Nexara is today — and is not

| Fact | Evidence |
|---|---|
| No product yet: contracts, schema, rules and simulator; no runnable program, API or UI | [README.md](../README.md) status, 24-12-2026 |
| No orders, customers, stops, deliveries or routes in the data model. The schema has organizations, users, sessions, assets, devices, sensors, slots, packets, records and readings | `contracts/sql/migrations/0001_schema.sql` table list |
| The only "routing" in the repo is GraphHopper directions for the tier-2 simulator (DL-45) — roads and speeds, not route planning | [DEV_SIMULATOR.md](DEV_SIMULATOR.md) |
| Milestone 1 excludes trips and geofences; trips appear only in Sellable scope | [PRD.md](PRD.md) sections 3 and 5 |
| Building Pilot/Sellable features during Milestone 1 is forbidden | [AGENTS.md](../AGENTS.md) |

Consequence: there is currently **nothing to feed a route optimizer**. Optimizing routes requires, before any solver: an orders model (who, where, what cargo, which temperature zone, which window), a vehicle model (compartments, capacities, shifts), a road matrix builder, and a plan to store and dispatch. The solver is the last piece, not the first.

## 3. NVIDIA cuOpt, verified

Sources at the latest stable tag `v26.10.01` (12-11-2026); the `main` branch is the unreleased 26.12 development version and must not be quoted as a released API.

### 3.1 Identity and availability [D]

- `NVIDIA/cuopt`: Apache-2.0, created 08-04-2025, ≈1,198 stars on 28-12-2026, release cadence roughly every two months (RAPIDS schedule).
- On PyPI there is **no** package named `cuopt` (404). The wheels are `cuopt-cu12` and `cuopt-cu13`, version 26.10.1, license expression Apache-2.0. Choosing between them depends on the CUDA major version of the environment.
- Alternatives in the same README: conda (`rapidsai`/`nvidia` channels) and Docker images `nvidia/cuopt:<version>-cu12|cu13` (plus a FIPS UBI10 variant).
- The Python wheels are thin (≈2 MB); the real closure is the RAPIDS stack pinned to 26.10.*: `libcuopt-*`, `cudf-cu12/13`, `cupy-cuda12x/13x`, `rmm`, `pylibraft`, `numba` and more.

### 3.2 Routing capability [D]

`cuopt.routing.DataModel(n_locations, n_fleet, n_orders)` at v26.10.01 offers what a cold-chain planner needs structurally: cost and transit-time matrices (per vehicle type), multiple named capacity dimensions, vehicle time windows and breaks, order time windows and service times, pickup-and-delivery pairs, prizes for droppable orders, and **`add_order_vehicle_match` / `add_vehicle_order_match`** — the documented example is precisely refrigerated trucks for frozen food. Temperature enters only through such compatibility and capacity rules; the solver has no notion of degrees, pre-cooling or door openings. Time windows are int32 in the *same unit as the matrices* (minutes or seconds, caller's choice) — Nexara's "explicit units on every value" rule stays ours to enforce.

Input validation exists in the Python layer (`validation.py`: square matrices, sizes, non-negative values, earliest ≤ latest). It validates shape and ranges, not business meaning: a forgotten compatibility rule or a minutes/seconds mix-up passes it silently.

A self-hosted server form exists: container starts `cuopt_grpc_server` plus a REST proxy, and Python/C clients can forward solves to it. The README's container notes state that users must build security layers around the service.

### 3.3 Solver nature — the quality-relevant part [D]

- The routing solver is a **time-limited heuristic**. `SolverSettings` in the v26.10.01 Python API exposes `set_time_limit`, verbose/error logging and result dumps — **there is no seed parameter**. The routing-features document warns that with a limit of X seconds the solver "continues to run for X seconds even when there is no improvement", so wall-clock is always consumed and results depend on time budget, hardware load and version.
- Even the default limit is stated inconsistently between documents at the same tag (`10 + n/6` seconds in routing-features; `n/5` in the `set_time_limit` docstring). Version pinning includes pinning the docs.
- LP/QP are mature adjacent solvers and MIP is explicitly **beta**, valued for feasible solutions quickly, not for proving optimality. None of them decides *today's* adoption question, but together they are the option value mapped in §3.5 and §7.2 — and neither MIP nor the routing heuristic may ever be sold as guaranteeing an optimum.
- The cuOpt agent example (`cuopt-examples/cuopt-agent`) is a NeMo Agent Toolkit + LangChain application needing Docker, a GPU and an NVIDIA API key, built for a supply-chain LP scenario. Its own AGENTS.md makes ambiguity handling mandatory: clarify or solve every plausible interpretation, never pick silently.

### 3.4 System requirements vs. the development machine [D]

Minimums at v26.10.01: Volta-or-newer GPU (compute capability ≥ 7.0), CUDA 12.0+ (driver ≥ 525.60.13) or CUDA 13 (driver ≥ 580.65.06), Python ≥ 3.11 and ≤ 3.14, **16+ GB RAM, 100+ GB free NVMe**, Linux x86_64/aarch64 (Windows only via WSL2).

So an 8 GB-VRAM NVIDIA card is *probably* enough VRAM for small/medium routing instances — VRAM is not the binding constraint; RAM, disk, driver/CUDA/wheel matching and Fedora packaging are. None of this was run on the owner's machine (not tested here); claim only that the documented minima are met or not, machine by machine.

### 3.5 Beyond routing: LP, QP, MIP and conic solvers [D]

Routing is only one solver family in the same engine and APIs (C, Python, experimental Java, CLI, REST/gRPC server, and third-party modeling languages AMPL, GAMS, PuLP, Pyomo, JuMP and CVXPY). At `v26.10.01`:

| Family | Maturity and how it solves | Why it exists in the catalog |
|---|---|---|
| **LP** | Mature. Three methods — PDLP (first-order primal-dual hybrid gradient, GPU sparse products), barrier (interior point via cuDSS), dual simplex (CPU, small/medium) — can run concurrently and the fastest result is returned. LP/QP examples expose dual values and reduced costs (marginal sensitivity), which is an *explanation* feature, not just a number | Large continuous allocations (inventory, capacity) and sensitivity analysis: which constraint drives the cost |
| **QP** | Mature for quadratic objectives, with a caveat at this tag: barrier is currently the only method supporting quadratic objectives. Form `min xᵀQx + cᵀx` over linear constraints | Trade-offs cost vs risk/concentration (the supplier example minimizes `wᵀCw` subject to caps and a budget) |
| **QCQP / SOCP** | **Beta.** Convex quadratic constraints and second/third-order cone forms are translated internally to cones; among modeling languages only CVXPY supports them at this tag | Research surface. No Nexara use is proposed on a beta path |
| **MIP** | **Beta.** GPU primal heuristics (local search, feasibility pump/jump) find feasible solutions fast; CPU branch-and-bound improves the dual bound; proving optimality is still under development. The service adds incumbent and logging callbacks | Integer decisions: shifts, stock levels, facility choices — valuable *if* a discrete Nexara problem exists, never sellable as “proven optimal” |

[Laboratory note, not a benchmark: no LP/QP/MIP instance was executed for this document — there is no GPU in the research sandbox. Everything in this subsection is documented behavior at the cited tag, to be measured by the §9 spike before any use.]

### 3.6 Routing depth beyond basic VRP [D]

For any future planner, the relevant surface at `v26.10.01` is deeper than “cost matrix + capacities”:

- **Heterogeneous fleet:** one cost and one transit-time matrix (or waypoint graph) per vehicle type, distinct start and end locations, per-vehicle fixed costs, maximum cost/time limits, minimum-vehicle constraints, and dropping first/last depot trips when shifts start at home.
- **Work rules:** vehicle time windows, uniform and non-uniform breaks, and distance-based breaks (hard cumulative maximum, soft target with an objective penalty) — the shape of driver-rest rules, in whatever units the caller supplies consistently.
- **Demand flexibility:** several named capacity dimensions, order↔vehicle matching, pickup-and-delivery pairs on the same vehicle with precedence, and prizes that let the solver drop low-value stops instead of failing entirely.
- **Search control:** the solver evolves a population of routes until the time limit and returns the best; `add_initial_solutions` accepts previous/uploaded routes as a warm start, and `BatchSolve` runs many independent instances in parallel in one call.
- **Sparse road graphs:** `cuopt.distance_engine.WaypointMatrix` and cost/time waypoint graphs represent the network as a sparse graph instead of a dense `N×N` matrix (the intra-factory AMR example uses CSR waypoints). That removes one scaling wall — but building and validating that graph in Nexara is our work, fed by GraphHopper, not a free by-product.
- **Re-routing helper:** `construct_rerouting_model` rebuilds a model from a time of day, finished/partially-finished orders and new orders — under strong assumptions (fleet unchanged, a vehicle en route finishes its current stop, pickup-and-delivery only, one capacity dimension). It is a concept for dynamic cold-chain re-planning (§7.2), not a general real-time optimizer; initial solutions are the more general mechanism.
- **Statuses stay external:** `Assignment`, `SolutionStatus`, `ErrorStatus` and objective weights describe the result; they do not discharge Nexara's duty to validate it (§6).

### 3.7 Server mode, EARLI and agent skills [D]

- **Self-hosted server:** the container runs `cuopt_grpc_server` with a REST proxy; Python/C/CLI clients can forward LP/MIP/QP solves by setting `CUOPT_REMOTE_HOST/PORT` with no code change, and explicit gRPC clients submit/wait/cancel and stream logs and improving incumbents. For Nexara this matters architecturally — a Go `gps` binary could call a REST/gRPC adapter without embedding Python — but it creates a GPU service to operate and secure inside Algeria (the README requires building security layers around it), so it is a deployment decision, not a library import.
- **EARLI / AI-accelerated routing:** an RL agent trained offline proposes a population of routes that initializes cuOpt's genetic search (vendor example: 100 customers, 1 s budget, trained on São Paulo, shown on Rio). Potential quality gain at short budgets; cost is training data, generalization evidence and model governance. Research track, not a product dependency.
- **Agent skills and the agent example:** the repository ships skills for the cuOpt API entry point and gotchas, cuOpt internals development, autonomous MIP algorithm discovery, and multi-objective exploration; `cuopt-examples/cuopt-agent` is a NeMo Agent Toolkit + LangChain application for a supply-chain LP scenario (Docker, GPU, NVIDIA API key). The multi-objective skill adds no solver features — it orchestrates repeated solves into a Pareto frontier (payoff table, normalization, weighted-sum limits, ε-constraint sweeps) so a human chooses the trade-off instead of silently inheriting one weighting. Skills are development aids evaluated by NVIDIA on the unreleased 26.12 line; at any spike, re-read them at the pinned release tag.

## 4. The Google Colab CLI, verified

The "official Colab CLI" is real: `googlecolab/google-colab-cli`, Apache-2.0, PyPI package `google-colab-cli` **0.8.1** (05-12-2026), `requires-python >= 3.12`, Linux/macOS only. It was created on 17-04-2026: eight months old at the time of writing, still 0.x, and its own design documents record breaking changes to timeout semantics between September and December 2026.

What it does [D]: `colab new/exec/run/stop`, `colab install` (uv/pip on the VM), `upload/download`, session inspection. `colab run [--gpu T4|L4|G4|A100|H100] script.py` provisions a **fresh VM**, executes the local file in its kernel, propagates the exit code and tears the VM down (unless `--keep`).

Limits that shape any pipeline use [D]:

- **Idle timeout**: `--timeout` defaults to 30 s *without output* (raise it or pass 0). A silent `pip install` of the RAPIDS closure or a long quiet solve can be killed mid-flight.
- **Ephemeral by default**: each `colab run` is a new VM, so the cuOpt closure must be reinstalled every run unless a `--keep` session is reused or a cache is carried via Drive. Cold start (provision + install) is minutes; the solve is seconds. For small instances the loop is slower, not faster [I].
- **Entitlement and cost**: `--high-mem` requires Colab Pro/Pro+ on supported accelerators; `colab usage`/`colab pay` expose compute-unit balance and rates. "Free GPU in the cloud" is account- and quota-dependent, not a constant.
- **Auth**: OAuth2 by default (tokens via keyring, session metadata in `~/.config/colab-cli/sessions.json`), or ADC with the exact `gcloud` scopes documented upstream (`…/auth/colaboratory` is mandatory). Either way it is a *user's Google account*, interactively consented — not a machine credential Nexara controls.
- **Installing cuOpt there is environment-dependent by NVIDIA's own notebook**: the official example instructs uncommenting the install cell and choosing `cuopt-cu12` vs `cuopt-cu13` "based on your cuda version", after uninstalling conflicting `cuda-python` packages. That instruction existing is the evidence [D].

This sandbox could not execute the CLI end-to-end (Python 3.11 < 3.12; no Google account — and none should be introduced here). The CLI itself was therefore **not tested**; everything above is from its README, design docs and PyPI metadata.

## 5. Measured CPU baseline [P]

Same 8-location instance as NVIDIA's `cvrp_daily_deliveries.ipynb` (demands `[0,4,4,2,2,1,2,1]`, capacities `[8,8,4]`), on a 2-CPU, 3.8 GiB, GPU-less sandbox, plus a compatibility variant (location 6 only on vehicle 2). Brute force gives ground truth; OR-Tools 9.15.6755 (Apache-2.0, CPU, one ≈30 MB wheel, installed ephemerally with `uv` and an exact pin) matched the proven optimum in both runs of both instances:

| Instance | Brute-force optimum | OR-Tools (run 1 = run 2) |
|---|---|---|
| Plain CVRP | 26.2, 2 vehicles | 26.2 — MATCH |
| Location 6 only on vehicle 2 | 28.9, 3 vehicles | 28.9 — MATCH |

Evidence: [`evidencias/2026-12-28/cpu_vrp_baseline.log`](../evidencias/2026-12-28/cpu_vrp_baseline.log), script alongside it.

Honest limits: n=8 proves only that the *pattern* works today without GPU, account or network (matrix → model → solve → verify against known optimum). It says nothing about solver quality at 1,000 stops. Note also that OR-Tools consumed its full 3 s search limit each run: time-limited heuristics behave that way on CPU too — the difference is that Nexara can run, pin and repeat that experiment in CI today.

## 6. Fit against rules already in force

| Rule (source) | Consequence for cuOpt + Colab CLI |
|---|---|
| Scope discipline: no Pilot/Sellable in Milestone 1 (AGENTS.md, PRD) | Route planning is Sellable scope at earliest; adopting a planner now violates the rule regardless of tool quality |
| Hosting in Algeria, no foreign managed services (DL-16); personal data leaves the country only with authorisation (Law 18-07, SECURITY.md §7) | Colab is a foreign managed service: fictitious development data only, never customer positions or orders. Production cuOpt would have to be the self-hosted server inside the DL-26 two-server model |
| Core is Go stdlib only; product grows as one `gps` binary (ports.go, DL-32) | Any solver is an adapter/sidecar behind a port — new process (or service) to operate, version and secure. It can never enter the core package |
| Quality gate: one command on a fresh clone, deterministic, 15-min CI on `ubuntu-latest` with no credentials at build time (README, ARCHITECTURE §10, ci.yml) | GitHub runners have no GPU and must hold no Google tokens: neither cuOpt nor Colab can ever *gate* a change. DL-45 sets the precedent — powerful dev tools live outside the gate, with only stdlib unit tests inside (DL-47) |
| Supply chain: exact pins, hashes, 7-day wait (DL-24, DL-43); known Python gap = no hashes yet | cuOpt's closure (cudf/cupy/rmm/…) widens the known Python gap enormously; a top-level exact pin still floats the `26.10.*` wildcards underneath |
| Hard limits: UTC + explicit units; "I don't know" never becomes "fine" (AGENTS.md) | Whichever solver wins, Nexara must ship an independent validator (capacities, windows, compatibility, units, solver status) and surface infeasibility as infeasibility. The validator is most of the engineering; the solver is a commodity behind it |
| Organization comes only from the session; an org arriving via client, AI tool or MCP is rejected (CC-4) | A natural-language agent in the path is out. At most it may *propose* a model outside the trusted path, with the mandatory-ambiguity rule and deterministic validation — see DL-49 |

## 7. Would it improve development quality? — dimension by dimension

| Dimension | Effect of adopting cuOpt + Colab CLI **now** |
|---|---|
| Solver correctness at large scale | + in the abstract (GPU metaheuristic, maintained by NVIDIA, Apache-2.0) — but there is no orders problem to apply it to |
| Reproducibility | − time-limited heuristic with no seed in the Python API; results drift with budget/hardware/version; docs disagree on the default budget |
| The gate (fresh clone → green) | − cannot run in CI (no GPU, no credentials allowed); adds an un-gated, account-bound, network-bound step — the exact failure mode DL-45/DL-47 keep out |
| Supply-chain and secrets posture | − RAPIDS-scale closure, wildcard pins, OAuth tokens for a personal Google account |
| Legal/hosting posture (DL-16) | − production path via Colab is excluded; self-hosted GPU in Algeria is a funded-hardware decision, not a laptop decision |
| Development speed today | − cold installs per ephemeral VM, idle-timeout traps, wheel/CUDA matching; the work that actually blocks planning (orders model, matrices, validator) is identical for every solver |
| Development speed later (if planning is ever in scope) | + avoids writing a VRP metaheuristic — but Nexara would never write one: the measured CPU baseline already covers small/medium instances, and cuOpt remains available behind the port if measurements demand it |

**Answer to the owner's question:** no — installing this combination now would not make Nexara better software or measurably raise its quality; it would trade away determinism, gateability and hosting compliance for solver horsepower aimed at a scope that does not exist yet. The quality-raising move available today is the opposite order: keep the gate pure, and when/if planning enters scope, treat every solver as an untrusted adapter whose output a small, tested, stdlib validator must prove acceptable.

### 7.2 Future Nexara services this could unlock — option register, not a roadmap

If the owner ever expands Nexara beyond telemetry, cuOpt's families map to concrete future services. **None of these is approved scope.** Each row needs its own owner decision (a new P-question or decision), its own data model before any solver, and the §9 spike. “Horizon” is only the earliest phase where the underlying operations could exist.

| Future service | cuOpt family | What must exist first | Horizon / trigger |
|---|---|---|---|
| **Installer and field-service scheduling** — plan days of sensor registration, installation, correction and repair visits, matching technician skills to jobs | Routing: vehicle (=technician) windows, service times, skill matching via order↔vehicle match, breaks | Jobs model (who, where, skill, due date), technician roster and availability; Nexara today has the *installer persona* but no jobs | Pilot-adjacent internal operations; trigger: field work becomes a manual bottleneck with sizes attached |
| **Preventive maintenance and calibration scheduling** — decide *when* each asset is due (battery ageing, calibration dates, usage) and group visits efficiently | LP/MILP over a horizon + routing per day | Due-date/service history per sensor and asset (calibration records are already anticipated by DL-17); visit capacity | Pilot/Sellable; trigger: pharmacy-grade calibration duties at scale |
| **Refrigerated delivery route planning** — the originally asked use: assign orders to compartment-compatible vehicles, honour windows and capacities, minimize cost | Routing: heterogeneous fleet, capacity dimensions, order↔vehicle match, prizes, pickup-and-delivery | Orders model, vehicle/compartment model, shifts, road matrices, dispatch flow — none exists today | Sellable; trigger: a paying customer names planning as a requirement (P-12) |
| **Dynamic cold-chain re-planning** — on a temperature excursion, traffic or a breakdown, re-optimize the *remaining* stops and prioritize at-risk cargo, always behind human confirmation | Routing: initial solutions, re-routing model (with its §3.6 assumptions), prizes for at-risk loads; telemetry supplies state, never solver input directly | Live planning (§ above) plus order state, ETAs and safety rules; alerts stay rules-engine notices (DL-27) | Sellable; trigger: measured incident value, not enthusiasm |
| **Multi-objective plan choice** — present cost vs vehicles vs lateness vs emissions/fairness as a frontier and let the fleet manager pick the point | Repeated solves (any family) orchestrated as payoff table + ε-constraint sweeps, per the multi-objective skill pattern | Agreed objectives in explicit units; a UI that shows trade-offs instead of one opaque answer | Cross-cutting, once any planner exists |
| **Device/sensor inventory distribution** — how many units to pre-position per region/installer, safety stock and transfers between depots | LP/MILP in the “fleet sizing and transfers” pattern of the car-rental example | Stock locations, demand/lead-time assumptions; internal operations data | Scale-up operations; trigger: stock-outs or transfer costs become measurable |
| **Batch planning as a platform service** — plan many organizations/depots in parallel | BatchSolve + self-hosted server with async jobs | Multi-tenant planning design under RLS/CC-4, quotas, GPU capacity inside Algeria (DL-16/DL-26) | Only if planning itself is sold to many customers |
| **Coverage analysis** — where a depot/technician base should be to serve demand within time | MIP facility-location pattern (beta) / capacitated allocation examples | Candidate sites and demand points; explicit beta caveat in any answer given | Internal expansion decision, occasionally |

Deliberately **not** turned into services: the telemetry core (ingestion ACK, decoder, RLS isolation, freshness and alert rules are deterministic and already the product's trust base); QP/QCQP/SOCP as customer-facing promises while beta/research; portfolio/diet-style examples, which prove generality but map to no Nexara problem; and any natural-language-to-model dispatch (§6, CC-4).

Even before any row is approved, two development-only gains are real but small: NVIDIA's examples, gotchas and skills teach correct solver modeling for a future spike, and the multi-objective discipline (show the frontier, don't hide the weighting) is worth adopting as a Nexara design rule for *any* future planner, CPU or GPU. Neither justifies a dependency today.

## 8. Decision (DL-49, Recommended — pending owner confirmation)

1. **No cuOpt and no Colab CLI in the product, the build or CI.** No dependency is added to `mise.toml`, `go.mod` or any PEP 723 script for this.
2. **Colab (web or CLI) is a fictitious-data experimentation surface only** (DL-45 tier-2 pattern). No customer, position, order or credential data ever reaches it (DL-16).
3. **When a decision service from §7.2 is approved as scope (P-12 for planning; a successor question per service),** the solver sits behind a port (`RoutePlanner`/solver port, in the style of `ports.go`), with the matrix builder fed by the self-hosted GraphHopper of DL-45, an independent validator in the core boundary, and a CPU solver (OR-Tools class) as the default candidate. cuOpt enters only as a spike candidate, and production only as the self-hosted server in Algeria. The §7.2 catalog is an option register: listing a service there approves nothing.
4. **No natural-language agent in the trusted path.** An agent may draft models outside it under the mandatory-ambiguity rule; validation and dispatch stay deterministic and human-owned (CC-4).
5. **Writing our own VRP solver stays discarded** — for the same reason Traccar stays out of the data path (CC-1): buy the commodity, own the contracts.

### Revisit triggers (measurements, not enthusiasm)

| Trigger | How it would be measured |
|---|---|
| Planning approved as Sellable scope | P-12 closed by the owner |
| CPU baseline misses budget | Spike (§9): latency or objective gap vs best-known on pilot-scale fictitious instances (fleet/deliveries sizes from pilot data) |
| Paying customer requires planning or frequent re-optimization | Signed requirement naming trips/planning, with sizes and latency attached |
| GPU capacity funded inside the two-server model | DL-26 hardware budget explicitly includes a Volta+ GPU host in Algeria |

## 9. If a spike is approved: protocol

Time-boxed, outside the gate, scripts under a future `tools/` folder in the DL-45 pattern (committed scripts, ignored heavy artefacts, localhost/third-party state outside the repo), evidence appended under `evidencias/<date>/`:

1. Fictitious instances only: the §5 baseline instances (brute-force checked), plus a Gehring–Homberger-style 100-stop and 1,000-stop instance as used in NVIDIA's examples, with matrices from the tier-2 GraphHopper (Algeria extract).
2. Same instances, same validator, two adapters: CPU (OR-Tools) vs cuOpt (local GPU if available, else one Colab GPU session with fictitious data).
3. Record per adapter: cold install time and closure size, solve wall time at fixed budgets, objective vs best-known/brute optimum, validator verdicts, and mutated-input tests (wrong units, broken compatibility, infeasible window → must be caught).
4. Exit rule: cuOpt is adopted only if it beats the CPU adapter on the pilot-scale instance by a margin that pays for its GPU, closure and operations — and the finding is recorded as a new DL before any product code changes.

## 10. Architecture sketch, if ever adopted

```
orders + fleet (future schema; org from session only, CC-4)
        │
        ▼
matrix builder ── GraphHopper (self-hosted, Algeria extract, DL-45)
        │
        ▼
RoutePlanner port (contracts/go style; explicit units, UTC)
        ├── adapter: CPU solver (default)
        └── adapter: cuOpt server (self-hosted in Algeria, DL-16/DL-26)
        │
        ▼
independent validator (pure function; capacities, windows,
compatibility, units, solver status) ──reject──▶ visible error
        │ accept
        ▼
plan stored as draft ── human dispatch (never solver-direct)
```

Telemetry (Teltonika/EYE) feeds *state* into this picture (vehicle position, compartment temperature, door events) — it does not enter a solver call, and a cold-break alert remains a rules-engine notice (DL-27), not a re-optimization trigger, until planning scope and the hardware tests (QUESTIONS §3) say otherwise.

## Appendix A. Versions checked on 28-12-2026

| Component | Version / identifier | Source |
|---|---|---|
| NVIDIA cuOpt | release `v26.10.01` (12-11-2026); `main` = 26.12 dev | github.com/NVIDIA/cuopt @ tag |
| cuOpt wheels | `cuopt-cu12`/`cuopt-cu13` 26.10.1, Apache-2.0 | PyPI metadata |
| cuOpt examples | `last_mile_delivery/cvrp_daily_deliveries.ipynb`, `colab_setup/`, `routing_optimization_over_server/`, `workforce_optimization/`, `car_rental_optimization/`, `supplier_selection/`, `intra-factory_transport/`, `AI-accelerated-routing/` (EARLI), `cuopt-agent/` | github.com/NVIDIA/cuopt-examples |
| cuOpt docs (full surface) | `introduction.rst`, `convex-features.rst`, `milp-features.rst`, `routing-features.rst`, `cuopt-server/`, `cuopt-grpc/` at `v26.10.01`; `skills/` on `main` (26.12 dev — recheck at the release tag used) | github.com/NVIDIA/cuopt @ tag/main |
| Google Colab CLI | `google-colab-cli` 0.8.1 (05-12-2026), created 17-04-2026 | github.com/googlecolab/google-colab-cli + PyPI |
| OR-Tools (baseline) | 9.15.6755 (14-01-2026), Apache-2.0 | PyPI + `evidencias/2026-12-28/` |
| Nexara base | `28ea771` (main) | this repository |
ols (baseline) | 9.15.6755 (14-01-2026), Apache-2.0 | PyPI + `evidencias/2026-12-28/` |
| Nexara base | `28ea771` (main) | this repository |
