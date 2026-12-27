# Development simulator (tier 2, DL-45)

27 December 2026 · Decision: [DL-45](DECISIONS.md) · Research: [`evidencias/2026-12-27/gps-simulator-tools.csv`](../evidencias/2026-12-27/gps-simulator-tools.csv) · Sources: [SOURCES.md](SOURCES.md)

**Purpose:** develop against a GPS device that behaves like real Teltonika hardware
— roads, speeds, ignition, offline buffering, bad mobile networks — **before any
physical GPS exists**, so that when one arrives only field-level details remain
([QUESTIONS.md](QUESTIONS.md) hardware tests).

**Two tiers, never mixed (DL-45):**

| Tier | What | Where | Gates CI? |
|---|---|---|---|
| 1 — internal | `simgps` in `contracts/go/internal/simgps`, deterministic by seed | This repo, Go stdlib | Yes (acceptance + load) |
| 2 — external | `mb_gps_emulator` + GraphHopper (Algeria) + Toxiproxy | `tools/devsim/` (scripts only; clones/data ignored) | **Never** |

Tier 2 is a development tool, not part of the product binary (DL-32) and not part
of the pinned product stack (DL-39). Everything it binds is **localhost only**.

```
GraphHopper (Algeria OSM) ──routes/speeds──► mb_gps_emulator ──Codec 8/8E TCP──► [Toxiproxy] ──► gps ingest
  tools/devsim/run-graphhopper.sh              web UI :5057                         :15027          (H1-06)
```

## Pinned versions

| Tool | Version | Source |
|---|---|---|
| `mb_gps_emulator` | commit `8071931381d9e60f9bf8870adf2fd16d28705a8a` (2026-12-11), MIT | github.com/ffbmarcinbrodowski/mb_gps_emulator |
| GraphHopper | `11.1`, `graphhopper-web-11.1.jar`, Apache-2.0 | github.com/graphhopper/graphhopper releases |
| Algeria roads | `algeria-latest.osm.pbf` (~285 MB), ODbL | download.geofabrik.de/africa/algeria.html |
| Toxiproxy | `ghcr.io/shopify/toxiproxy:v2.13.0`, MIT | github.com/Shopify/toxiproxy |

## Prerequisites (development machine only, not the product stack)

- Docker with the Compose plugin (only for Toxiproxy).
- A JDK 21+ (`java -version`). On Fedora: `mise use java@21` in a scratch
  directory, or the distro OpenJDK. The product stack in `mise.toml` is unchanged.
- `uv` (already pinned by the project, DL-21/DL-39) for the emulator's Python env.
- `git`, `curl`.

## Setup (once)

```bash
tools/devsim/setup.sh
```

The script is idempotent. It only writes under `tools/devsim/` (git-ignored):

| Path | Content |
|---|---|
| `tools/devsim/data/algeria-latest.osm.pbf` | Geofabrik extract (~285 MB) |
| `tools/devsim/data/graphhopper-web-11.1.jar`, `config-example.yml` | GraphHopper release + config |
| `tools/devsim/data/graph-cache/` | Imported graph (created on first start) |
| `tools/devsim/vendor/mb_gps_emulator/` | Clone at the pinned commit |
| `tools/devsim/vendor/.venv/` | `uv` environment with the emulator's `requirements.txt` |

Delete `tools/devsim/data` and `tools/devsim/vendor`, then re-run the script, to
reset tier 2 completely. Nothing else in the repo is touched.

## Run

Start in this order. First GraphHopper import takes minutes and ~2 GB RAM;
later starts load the cached graph.

```bash
# 1. Routing (http://127.0.0.1:8989)
tools/devsim/run-graphhopper.sh

# 2. Network impairment (optional; API http://127.0.0.1:8474)
docker compose -f tools/devsim/compose.yaml up -d

# 3. Nexara ingestion (requires H1-06; until it exists use the emulator's
#    fake server instead: vendor/mb_gps_emulator/tools/fake_server.py :5055)
mise run db
GPS_DB_INGEST=… GPS_TCP_ADDR=… gps ingest

# 4. Emulator web UI (http://127.0.0.1:5057) - no authentication: localhost only
cd tools/devsim/vendor/mb_gps_emulator
GRAPHHOPPER_ROUTE_URL=http://127.0.0.1:8989/route ../.venv/bin/python -m web
```

Toxiproxy profiles (optional, via its API — device → `127.0.0.1:15027` → ingest):

```bash
# Create the proxy once (upstream: host-reachable ingestion port)
curl -s -X POST -H 'Content-Type: application/json' -d \
  '{"name":"nexara-ingest","listen":"0.0.0.0:15027","upstream":"host.docker.internal:5027"}' \
  http://127.0.0.1:8474/proxies
# Desert outage: 100% packet loss while the toxic exists; delete it to heal
curl -s -X POST -H 'Content-Type: application/json' -d \
  '{"name":"outage","type":"packet_loss","toxicity":1.0,"attributes":{"percentage":100}}' \
  http://127.0.0.1:8474/proxies/nexara-ingest/toxics
```

## Drive a virtual device

1. **Servers → add**: name, host `127.0.0.1`, port `15027` (via Toxiproxy) or the
   ingestion port directly; skip the Traccar-API fields (this is not Traccar).
2. **Devices → add**: generate an IMEI (test range) or type one; the same IMEI
   must be registered in Nexara, otherwise ingestion answers `0x00` and the
   device shows "Server rejected IMEI" — that is real Teltonika behaviour, keep it.
3. **Route tab**: click start (e.g. Algiers), destination and any stops on the
   map; GraphHopper returns the real road route back. Return route is separate.
4. **Start** the device. Records follow the Teltonika acquisition policy
   (periodic / heading ≥10° / Δspeed ≥10 km/h / 100 m travelled, ignition
   events, 1 h on-stop, 120 s send period — R34 below), with speed,
   braking and curves from the road, and an offline buffer that flushes with
   original timestamps after an outage. Events (crash, towing, GSM jamming,
   power cut, harsh driving, overspeed) can be triggered from the UI.

## Known gaps (tracked, not hidden)

From the research CSV (`evidencias/2026-12-27/gps-simulator-tools.csv`):

- **R02 — EYE sensors:** ✅ implemented in the local fork patch
  (`tools/devsim/patches/mb-eye-fmc.patch`, applied by `setup.sh`): first-order
  thermal model per slot (reefer pull-down, insulated warm-up, fast door-open
  ingress), IO 10800–10827 (temperature/humidity/magnet/low-battery/voltage),
  door-open/close events drive magnet + ingress, sensor-error slots report the
  raw 25000. Enable per device (`eye_enabled`) or with `EMULATOR_EYE_COUNT=2`.
  Still *assumed* until hardware confirms slot vs MAC mode — the mapping is the
  one in `contracts/json/teltonika_codec8e.py`.
- **R34 — FMC130 fidelity:** ✅ implemented in the same patch — **100 m**
  moving trigger, on-stop record after 1 h stationary with ignition off,
  send period (120 s) separate from record period (events flush at once),
  deep-sleep IO suppression (GSM/GNSS/PDOP/HDOP/odometers omitted).
- **Scale:** tier 2 is for dozens of devices with a UI. Thousands and CI load
  stay on tier 1 (`cmd/simulator`, H1-05).

## When the physical GPS arrives

1. Configure it with Teltonika Configurator using the same parameters the
   emulator was mirroring (server, ports, data acquisition, AVL ACK = parameter
   1004 on — DL-15).
2. Register its real IMEI; keep virtual IMEIs for virtual devices.
3. Capture the raw TCP stream (proxy/tcpdump) and reconcile field by field:
   trigger rules, buffer order after outages, EYE mode, sleep behaviour — the
   `QUESTIONS.md` hardware list. Replay captures later with `tcpreplay`;
   redact with `gpslint` (research R13) before any capture enters `evidencias/`.
4. Only then are simulator constants (thermal model, GNSS error) calibrated
   against reality. Tier 2 stays useful for scenarios hardware cannot produce
   on demand (2 h outage + cold-break in 30 s of simulated life).

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| Emulator: "Server rejected IMEI" | IMEI not registered server-side (`0x00` reply). Register it; this mirrors the real device |
| Route does not appear | GraphHopper down, wrong `GRAPHHOPPER_ROUTE_URL`, or first import still running (check `:8989`) |
| Device never connects via Toxiproxy | Proxy missing or upstream unreachable; check `http://127.0.0.1:8474/proxies` and `host-gateway` routing |
| Accidental real-world data in logs | Virtual IMEIs come from the emulator generator (test range); never point tier 2 at a production server |
